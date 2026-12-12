//! 采集执行器（2026-09-03）：云端账号 + 桌面客户端时，「浏览器操作」的载体。
//!
//! 【为什么要有它】用户在 Mac/Win 客户端里连的是云端账号：服务在机房，够不到他的 Chrome；
//! 整机版那条「本机浏览器」路在这里不存在。他要的是「像 Claude Code 一样的 Browser use 权限」——
//! 权限的载体只能是客户端本身：拿一枚采集令牌，在后台领活、用本机 Chrome（CDP）采、把结果交回。
//! 与插件是**同一套令牌、同一条任务队列、同一份解析器**，只是执行者从内容脚本换成了这里。
//!
//! 【它有多「哑」】开页 → 判登录墙 → 注入解析器 → 取值 → 交回。解析器与判据脚本每次从服务端
//! /api/ingest/executor 现取（平台改版修了解析器，客户端不用发版）；要开哪一页由服务端随任务给
//! （target），竞对的 handle、平台地址怎么拼，这里一概不知道。
//!
//! 【边界，与 lib/browser/local-collect.ts 那五条相同】
//!   只读：Runtime.evaluate 跑的是只读脚本，不点、不填、不提交，不替用户登录；
//!   一页复用（采完导航到 about:blank 留着，下次接着用），只碰自己留下的那一页；
//!   端点只在 127.0.0.1:9223（**采集专用浏览器**，见 collect_browser.rs）；绝不碰用户日常的 Chrome；
//!   令牌只存在 app_data_dir/executor.json，不进页面、不进日志。
use futures_util::{SinkExt, StreamExt};
use serde::{Deserialize, Serialize};
use std::path::PathBuf;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Mutex;
use std::time::Duration;
use tauri::{AppHandle, Manager};
use tokio_tungstenite::tungstenite::Message;

/// 自报给服务端的能力：只列这里真的会做的 kind。
/// 2026-09-16 起加创作者后台（collect_self_backend）、配方（collect_competitor_recipe / collect_self_recipe）：
/// 用户原话「每一个平台都可以通过插件或者调用浏览器的方式采集」。脚本仍从服务端现取——后台脚本是插件那份
/// self-backend.js，配方执行器是插件那份 tools/recipe-run.js，这里只是开页、注入、逐站读、交回。
pub const SUPPORTED_KINDS: &str = "collect_competitor,collect_self_profile,open_and_read,collect_self_backend,collect_competitor_recipe,collect_self_recipe";
/// 创作者后台一次最多走几站（入口 → 作品数据页…）。与插件 self-backend.js 的 beaconCoreAutoRoutes 上限同一个数。
const BACKEND_MAX_ROUTES: usize = 4;
/// 页面直读兜底的最低文字量：少于这个数的页面多半还没渲染完（冷启动第一次的典型样子），该走重试而不是交给模型读。
const PAGE_READ_MIN_CHARS: usize = 400;
/// 领活间隔。2026-09-05 从 60s 降到 20s：用户要「派下去立刻开始」——一分钟的等待在他眼里就是「没反应」。
/// 网页派活后还会 invoke `executor_kick` 让这边立刻领一次，20s 只是兜底。
const POLL_SECS: u64 = 20;
const MAX_TASKS_PER_WAKE: usize = 3;
const CDP_HTTP: &str = crate::collect_browser::COLLECT_CDP;

/// 撞上登录墙时等用户登录的轮数。每轮 = 3s sleep + **原地**看一眼（不导航，见 wait_until_logged_in）。
/// 80 轮 ≈ 4 分钟——够走完扫码/短信/二次验证，又不至于把执行器占太久。
const LOGIN_WAIT_ROUNDS: usize = 80;
/// 登录等待的墙钟上限：轮数之外再卡一道，因为「登录墙消失后回目标页复判」那几次要 settle，
/// 每次几秒到几十秒不等，只数轮数的话总时长没有上界。
const LOGIN_WAIT_BUDGET_SECS: u64 = 270;
/// 登录墙要**连续**几轮都不在了才算数：页面自己刷新的那一瞬间正文是空的，单看一轮会把它当成「登上了」。
const LOGIN_CLEAR_STREAK: usize = 2;
/// 一次等待里最多回目标页复判几次。用完就只原地看、不再导航——
/// 判据在某个站点上来回抖的话，这个上限保证我们不会变回「隔几秒刷他一次」。
const LOGIN_MAX_RECHECKS: usize = 6;
/// 单个任务的硬超时。**必须大于登录等待预算**，否则等待会被腰斩、
/// 并报出一个与真实原因无关的超时（2026-09-04 审计查出的真实缺陷）。
/// 等待上限 270s + 最后一次复判的 settle（最坏 ~45s）+ 取脚本/渲染/解析的余量 → 420s。
const TASK_TIMEOUT_SECS: u64 = 420;

#[derive(Serialize, Deserialize, Clone, Debug)]
pub struct ExecutorConfig {
    pub base: String,
    pub token: String,
}

#[derive(Serialize, Clone, Debug, Default)]
#[serde(rename_all = "camelCase")]
pub struct ExecutorStatus {
    pub registered: bool,
    pub base: Option<String>,
    pub last_poll_at: Option<String>,
    pub last_error: Option<String>,
    pub done: u32,
    /// 这台机器的名字（2026-09-05 审计 #29）：同一个账号两台电脑都登记时，令牌标签得分得开。
    /// 签令牌是网页那边做的（页面拿不到主机名），所以由壳报上去。
    #[serde(default)]
    pub host: String,
}

/// 机器名：mac 上优先「系统设置里的电脑名」（Jiang 的 MacBook Pro），比 hostname 的 xxx.local 好认；
/// Windows 用 COMPUTERNAME；都拿不到就空串（标签退回没有机器名的老样子）。
fn host_name() -> String {
    #[cfg(target_os = "macos")]
    {
        if let Ok(out) = std::process::Command::new("scutil").args(["--get", "ComputerName"]).output() {
            let s = String::from_utf8_lossy(&out.stdout).trim().to_string();
            if !s.is_empty() {
                return s.chars().take(30).collect();
            }
        }
    }
    for k in ["COMPUTERNAME", "HOSTNAME"] {
        if let Ok(v) = std::env::var(k) {
            let v = v.trim().to_string();
            if !v.is_empty() {
                return v.chars().take(30).collect();
            }
        }
    }
    if let Ok(out) = std::process::Command::new("hostname").output() {
        let s = String::from_utf8_lossy(&out.stdout).trim().trim_end_matches(".local").to_string();
        if !s.is_empty() {
            return s.chars().take(30).collect();
        }
    }
    String::new()
}

#[derive(Default)]
pub struct ExecutorState {
    pub status: Mutex<ExecutorStatus>,
    pub busy: AtomicBool,
    /// 【只认自己那一页】上一次任务用完、停在 about:blank 的那个 target id。
    ///
    /// 2026-09-04 真机：原先复用「/json/list 里任意一个 url==about:blank 的页」，
    /// 而用户为了登录平台，正是在采集浏览器里那唯一一个标签上打开站点的——
    /// 执行器下一分钟领活时把**他正在用的那一页**导航去目标站，采完又导航回 about:blank。
    /// 用户看到的就是「打开站点、刷新一下，又回到 about:blank」，登录根本做不完。
    /// 记住 id 之后：只复用自己留下的那一页，且它必须仍停在 about:blank；
    /// 用户在那页上打开了别的东西，就另开一页，绝不抢。
    pub parked: Mutex<Option<String>>,
}

fn config_path(app: &AppHandle) -> Result<PathBuf, String> {
    app.path()
        .app_data_dir()
        .map(|d| d.join("executor.json"))
        .map_err(|e| format!("找不到数据目录：{e}"))
}

pub fn load_config(app: &AppHandle) -> Option<ExecutorConfig> {
    let p = config_path(app).ok()?;
    let s = std::fs::read_to_string(p).ok()?;
    serde_json::from_str(&s).ok()
}

fn save_config(app: &AppHandle, cfg: &ExecutorConfig) -> Result<(), String> {
    let p = config_path(app)?;
    if let Some(dir) = p.parent() {
        std::fs::create_dir_all(dir).map_err(|e| format!("建不了数据目录：{e}"))?;
    }
    std::fs::write(&p, serde_json::to_string(cfg).map_err(|e| e.to_string())?).map_err(|e| format!("写不了配置：{e}"))?;
    #[cfg(unix)]
    {
        use std::os::unix::fs::PermissionsExt;
        // 令牌等于工作区的采集钥匙：只许本人读
        let _ = std::fs::set_permissions(&p, std::fs::Permissions::from_mode(0o600));
    }
    Ok(())
}

fn clear_config(app: &AppHandle) -> Result<(), String> {
    let p = config_path(app)?;
    if p.exists() {
        std::fs::remove_file(&p).map_err(|e| format!("删不掉配置：{e}"))?;
    }
    Ok(())
}

/// 只接受 https 站点，或本机（http://localhost / 127.0.0.1）——令牌不能被交给一个明文的远端。
fn validate_base(base: &str) -> Result<String, String> {
    let b = base.trim().trim_end_matches('/');
    let (scheme, rest) = b.split_once("://").ok_or("地址格式不对")?;
    let host = rest.split('/').next().unwrap_or("").split(':').next().unwrap_or("");
    let local = host == "localhost" || host == "127.0.0.1";
    if scheme == "https" || (scheme == "http" && local) {
        Ok(b.to_string())
    } else {
        Err("只接受 https 站点或本机地址".into())
    }
}

fn now_hhmm() -> String {
    // 不引时区库：按北京时间（UTC+8）给个「几点几分」，够界面用
    let secs = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let day = (secs + 8 * 3600) % 86400;
    format!("{:02}:{:02}", day / 3600, (day % 3600) / 60)
}

fn set_status(app: &AppHandle, f: impl FnOnce(&mut ExecutorStatus)) {
    if let Some(state) = app.try_state::<ExecutorState>() {
        if let Ok(mut s) = state.status.lock() {
            f(&mut s);
        }
    }
}

#[tauri::command]
pub fn register_executor(app: AppHandle, base: String, token: String) -> Result<(), String> {
    let base = validate_base(&base)?;
    let token = token.trim().to_string();
    if !token.starts_with("bcn_") || token.len() < 16 {
        return Err("这不像一枚采集令牌".into());
    }
    save_config(&app, &ExecutorConfig { base: base.clone(), token })?;
    set_status(&app, |s| {
        s.registered = true;
        s.base = Some(base);
        s.last_error = None;
    });
    // 登记完立刻领一轮，别让用户等到下一个整分钟
    let h = app.clone();
    tauri::async_runtime::spawn(async move { run_once(&h).await });
    Ok(())
}

#[tauri::command]
pub fn unregister_executor(app: AppHandle) -> Result<(), String> {
    clear_config(&app)?;
    set_status(&app, |s| {
        *s = ExecutorStatus::default();
    });
    Ok(())
}

/// 网页派完活立刻叫执行器领一次（2026-09-05）。
///
/// 服务端够不到客户端，只能客户端去领；等 20 秒的轮询在用户眼里就是「派了没反应」。
/// 网页与壳在同一个 webview 里，派活工具一返回就 invoke 这个命令。
/// busy 时（上一轮还在跑）直接返回：run_once 自己会跳过，不会并发跑两轮。
#[tauri::command]
pub fn executor_kick(app: AppHandle) {
    let h = app.clone();
    tauri::async_runtime::spawn(async move { run_once(&h).await });
}

#[tauri::command]
pub fn executor_status(app: AppHandle) -> ExecutorStatus {
    let cfg = load_config(&app);
    let mut s = app
        .try_state::<ExecutorState>()
        .and_then(|st| st.status.lock().ok().map(|g| g.clone()))
        .unwrap_or_default();
    s.registered = cfg.is_some();
    s.host = host_name();
    if s.base.is_none() {
        s.base = cfg.map(|c| c.base);
    }
    s
}

/// 启动后台轮询：每分钟看一眼有没有活。没登记就什么都不做（不发任何请求）。
pub fn start_loop(app: AppHandle) {
    tauri::async_runtime::spawn(async move {
        loop {
            run_once(&app).await;
            tokio::time::sleep(Duration::from_secs(POLL_SECS)).await;
        }
    });
}

async fn run_once(app: &AppHandle) {
    let Some(cfg) = load_config(app) else { return };
    let Some(state) = app.try_state::<ExecutorState>() else { return };
    if state.busy.swap(true, Ordering::SeqCst) {
        return; // 上一轮还在跑（一页最长一分多钟），这轮跳过
    }
    let r = poll_and_run(app, &cfg).await;
    let stamp = now_hhmm();
    set_status(app, |s| {
        s.last_poll_at = Some(stamp);
        s.last_error = r.as_ref().err().cloned();
    });
    state.busy.store(false, Ordering::SeqCst);
}

async fn poll_and_run(app: &AppHandle, cfg: &ExecutorConfig) -> Result<(), String> {
    let client = reqwest::Client::builder()
        .timeout(Duration::from_secs(25))
        .build()
        .map_err(|e| e.to_string())?;

    for _ in 0..MAX_TASKS_PER_WAKE {
        let res = client
            .get(format!("{}/api/ingest/tasks", cfg.base))
            .header("x-beacon-ingest-token", &cfg.token)
            .header("x-beacon-ingest-kinds", SUPPORTED_KINDS)
            .send()
            .await
            .map_err(|e| format!("连不上工作区：{e}"))?;
        if res.status().as_u16() == 401 {
            let _ = clear_config(app);
            set_status(app, |s| { s.registered = false; s.base = None; });
            return Err("采集令牌已被吊销，登记已解除。请在页面顶部重新点「允许」。".into());
        }
        let v: serde_json::Value = res.json().await.map_err(|e| format!("领活回应不是 JSON：{e}"))?;
        let supports_need_login = server_supports_need_login(&v);
        let Some(task) = v.get("task").filter(|t| !t.is_null()) else { return Ok(()) };
        // 把「这台服务端认不认得中途求助」随任务带下去：execute 里没有领活回应可看
        let mut task = task.clone();
        task["__supportsNeedLogin"] = serde_json::Value::Bool(supports_need_login);
        let task = &task;
        let task_id = task["id"].as_str().unwrap_or("").to_string();
        if task_id.is_empty() {
            return Ok(());
        }

        // 领到活了才去碰浏览器：没活的时候不要每分钟探一次 Chrome
        let (cold, mut outcome) = match ensure_cdp(app) {
            Ok(cold) => (cold, execute_with_timeout(app, &client, cfg, task).await),
            Err(e) => (false, Err(e)),
        };
        // 【冷启动的第一次失败：原地重跑一次，不交回去排队】（2026-09-15 真机）采集浏览器由这一轮刚拉起时，
        // 第一次尝试常常因为页面没渲染完/执行上下文没起来而失败；此前立刻交回失败 → 服务端按退避 10 分钟
        // 才让再领 → 用户等了 11 分钟，而第二次 20 秒就采完。这里趁还持有这条活（租约 15 分钟）直接再跑一次：
        // 复用的是同一页，不会再开窗口。要用户动手的错误（登录墙/人机验证）与「再试也一样」的错误不重跑。
        // 第一次的原因随最终结果一起交回（retriedAfter），服务端照样留档，且据此不再给第二次免退避。
        let mut retried_after: Option<String> = None;
        let first_err = match &outcome {
            Err(e) if cold && worth_inplace_retry(e) => Some(e.clone()),
            _ => None,
        };
        if let Some(first) = first_err {
            retried_after = Some(first);
            tokio::time::sleep(Duration::from_secs(3)).await;
            outcome = execute_with_timeout(app, &client, cfg, task).await;
        }

        let mut body = match &outcome {
            Ok(Outcome::Parsed(p)) => serde_json::json!({ "taskId": task_id, "ok": true, "parsed": p }),
            Ok(Outcome::Read(d)) => serde_json::json!({ "taskId": task_id, "ok": true, "data": d }),
            Err(e) => serde_json::json!({ "taskId": task_id, "ok": false, "error": e.chars().take(300).collect::<String>() }),
        };
        if let Some(first) = &retried_after {
            body["retriedAfter"] = serde_json::Value::String(first.chars().take(300).collect());
        }
        // 【交活必须看回应】（2026-09-04 审计）原先 `let _ = ...send()`：网络抖一下、服务端 500、
        // 令牌被吊销（401）、活已被取代（409）——一律当成功记 done，客户端一片安静，
        // 服务端那条任务仍是 claimed，15 分钟后被重领再采一遍。
        let resp = client
            .post(format!("{}/api/ingest/tasks", cfg.base))
            .header("x-beacon-ingest-token", &cfg.token)
            .json(&body)
            .send()
            .await;
        match resp {
            Err(e) => return Err(format!("采完了但交不回去（{e}）；服务端会在租约到期后重派，这一轮先停")),
            Ok(r) if r.status().as_u16() == 401 => {
                // 令牌被吊销：登记文件留着只会让状态一直显示「已登记」。清掉，让顶部提示重新出现「允许」按钮。
                let _ = clear_config(app);
                set_status(app, |s| { s.registered = false; s.base = None; });
                return Err("采集令牌已被吊销，登记已解除。请在页面顶部重新点「允许」。".into());
            }
            Ok(r) if !r.status().is_success() => {
                let code = r.status().as_u16();
                let text = r.text().await.unwrap_or_default();
                let msg = serde_json::from_str::<serde_json::Value>(&text).ok()
                    .and_then(|v| v["error"].as_str().map(|x| x.to_string()))
                    .unwrap_or_else(|| text.chars().take(120).collect());
                // 409 = 这条活已被取代/取消/别人重领，结果不收——不是错，如实记一笔即可
                if code == 409 { set_status(app, |s| s.last_error = Some(format!("这条活服务端没收（{msg}）"))); continue; }
                return Err(format!("交活被拒（HTTP {code}）：{msg}"));
            }
            Ok(_) => {}
        }
        match outcome {
            Ok(_) => set_status(app, |s| s.done += 1),
            Err(e) => return Err(e),
        }
    }
    Ok(())
}

/// 保证**采集专用浏览器**带着调试端口在跑。
///
/// 【2026-09-04 改：不再用日常 Chrome】原先走 `launch_collect_browser`（日常 profile、9222），
/// 真机三次失败在同一句「Chrome 正开着但没打开调试端口，请先 ⌘Q」——而且就算他退出了也没用：
/// **Chrome ≥136 拒绝在默认 user-data-dir 上开调试端口**，他机器上是 152。
/// 现在起独立 profile 的采集浏览器（9223），与他日常的 Chrome 互不干扰，他什么都不用退出。
/// 返回 true = 采集浏览器是这一次刚拉起来的（冷启动），见 collect_browser::ensure_reporting。
fn ensure_cdp(app: &AppHandle) -> Result<bool, String> {
    crate::collect_browser::ensure_reporting(app).map(|(_, cold)| cold)
}

/// 单任务带硬超时地跑一遍。
///
/// 【超时必须容得下登录等待】2026-09-04 审计：这里原本是 120 秒，而登录墙分支要等用户
/// 登录（上限 LOGIN_WAIT_BUDGET_SECS）。于是用户正在输密码、界面上却已经报
/// 「这一页超过两分钟没跑完」——一个与真实原因毫不相干的理由，而那句写好的
/// 「去采集浏览器窗口里登录」永远执行不到。超时值必须由等待预算推出来，不能各写各的。
async fn execute_with_timeout(app: &AppHandle, client: &reqwest::Client, cfg: &ExecutorConfig, task: &serde_json::Value) -> Result<Outcome, String> {
    tokio::time::timeout(Duration::from_secs(TASK_TIMEOUT_SECS), execute(app, client, cfg, task))
        .await
        .unwrap_or_else(|_| Err(format!("这一页超过 {} 分钟没跑完，放弃", TASK_TIMEOUT_SECS / 60)))
}

/// 这个错误值不值得原地再跑一次（只在冷启动那一次用）。
///
/// 只排除两类：要用户动手的（再跑只会把登录页再弹到他面前），与「再跑一遍也是同一句」的
/// （版本不认识 / 连不上站点 / 取不到脚本 / 已经跑满超时）。其余——页面没准备好、调试通道、
/// 解析器在这一页认不出主页、取不到内容——都是冷启动那一次的典型样子。
/// 措辞与服务端 lib/browser-task/kinds.ts 的 USER_ACTION_ERROR_HINTS 对齐，改一边要改另一边。
fn worth_inplace_retry(err: &str) -> bool {
    const SKIP: &[&str] = &[
        "等你在采集浏览器里登录", "所以读不到你的内容", "人机验证", "访问过于频繁",
        "不认识", "打不开这个网址", "取不到解析脚本", "解析脚本回应", "没带目标地址", "脚本包里没有", "没跑完，放弃",
    ];
    !SKIP.iter().any(|s| err.contains(s))
}

/// 页面上那圈「烽火台正在采集」的标识（2026-09-04，用户点名要）。
///
/// 【为什么要有】采集浏览器是我们替他开的，页面会自己跳转、滚动。没有标识的话，
/// 他分不清「这一页是烽火台在采」还是「我自己开的页出问题了」——真机上他就是这么困惑的。
/// 一圈边框 + 右上角一行字，`pointer-events:none` 保证不挡他任何操作（比如在登录页输账号）。
/// 采完 close() 会把页导航回 about:blank，标识随之消失；中途失败也不留残留。
const BADGE_ON: &str = r#"(() => {
  const ID = '__beacon_collect_badge__';
  if (document.getElementById(ID)) return true;
  const box = document.createElement('div');
  box.id = ID;
  box.setAttribute('aria-hidden', 'true');
  box.style.cssText = [
    'position:fixed', 'inset:0', 'z-index:2147483647', 'pointer-events:none',
    'border:3px solid #f26b3a', 'box-shadow:inset 0 0 0 1px rgba(255,255,255,.6)',
  ].join(';');
  const tag = document.createElement('div');
  tag.textContent = '\u70fd\u706b\u53f0 \u00b7 \u6b63\u5728\u91c7\u96c6\u8fd9\u4e00\u9875\uff08\u53ea\u8bfb\uff09';
  tag.style.cssText = [
    'position:absolute', 'top:8px', 'right:8px', 'background:#f26b3a', 'color:#fff',
    'font:600 12px/1.6 -apple-system,BlinkMacSystemFont,\'Segoe UI\',sans-serif',
    'padding:4px 10px', 'border-radius:0 0 0 8px', 'letter-spacing:.3px',
  ].join(';');
  box.appendChild(tag);
  (document.body || document.documentElement).appendChild(box);
  return true;
})()"#;

/// 撞上登录墙时把标识换成「请在这一页登录」——同一圈边框，换一句话。
const BADGE_LOGIN: &str = r#"(() => {
  const ID = '__beacon_collect_badge__';
  const box = document.getElementById(ID);
  const t = box && box.firstChild;
  if (t) t.textContent = '\u70fd\u706b\u53f0 \u00b7 \u8bf7\u5728\u8fd9\u4e00\u9875\u767b\u5f55\uff0c\u767b\u5b8c\u5b83\u4f1a\u81ea\u5df1\u63a5\u7740\u91c7';
  return true;
})()"#;

enum Outcome {
    Parsed(serde_json::Value),
    Read(serde_json::Value),
}

async fn execute(app: &AppHandle, client: &reqwest::Client, cfg: &ExecutorConfig, task: &serde_json::Value) -> Result<Outcome, String> {
    let kind = task["kind"].as_str().unwrap_or("");
    let url = task["target"]["url"].as_str().ok_or("这条任务没带目标地址（服务端太旧？）")?.to_string();
    let platform = task["target"]["platform"].as_str().unwrap_or("").to_string();

    // 脚本每次现取：解析器在服务端修了，这里立刻跟上。kind 决定脚本包长什么样（主页解析器 / 后台脚本 / 配方）
    let scripts: serde_json::Value = client
        .get(format!("{}/api/ingest/executor?platform={}&kind={}", cfg.base, platform, kind))
        .header("x-beacon-ingest-token", &cfg.token)
        .send()
        .await
        .map_err(|e| format!("取不到解析脚本：{e}"))?
        .json()
        .await
        .map_err(|e| format!("解析脚本回应不是 JSON：{e}"))?;
    if scripts["ok"] != true {
        return Err(scripts["error"].as_str().unwrap_or("取不到解析脚本").to_string());
    }
    let login_wall = scripts["loginWall"].as_str().ok_or("脚本包里没有登录墙判据")?;
    let collect = scripts["collect"].as_str().ok_or("脚本包里没有采集函数")?;
    let read_text = scripts["readText"].as_str().ok_or("脚本包里没有读正文函数")?;

    // 旧服务端不认识 need_login，一律不发（见 server_supports_need_login）
    let help = task["id"]
        .as_str()
        .filter(|_| task["__supportsNeedLogin"] == true)
        .map(|id| LoginHelp { client, cfg, task_id: id.to_string(), platform: platform.clone() });
    let help = help.as_ref();

    let mut page = Cdp::open(app, &url).await?;
    let r = match kind {
        "collect_self_backend" => run_backend(&mut page, &url, login_wall, &scripts, help).await,
        "collect_competitor_recipe" | "collect_self_recipe" => run_recipe(&mut page, &url, login_wall, &scripts, help).await,
        _ => run_in_page(&mut page, &url, kind, login_wall, collect, read_text, &scripts, help).await,
    };
    // 【让他去登录时绝不清页】否则我们一边说「窗口停在这一页请登录」，一边把它导航回 about:blank
    // ——2026-09-04 真机（小红书）撞到的正是这个。park=false 时页面原样留着，也不记进 parked，
    // 下次任务另开一页，绝不抢这一页。
    // 【要用户登录时：页面留着，但仍然记住它】2026-09-04 真机：等待超时后既不清页也不记录，
    // 于是下一个任务另开一页，登录页越堆越多（真机上堆到 5 个）。正确做法是页面原样留在登录页
    // 让他登，同时把 id 记下来——下次任务直接复用**这一页**（他多半就是在这一页登的，
    // 复用等于自动确认他登好了没），既不清掉他要登的东西，也不再堆新页。
    let needs_login = matches!(&r, Err(e) if e.contains("登录"));
    page.close_keeping(app, !needs_login).await;
    r
}

/// 登录求助的上下文：卡在登录页时，把那一页拍下来发给**派活的那个人**（2026-09-17）。
///
/// 【为什么要有这一步】执行器本来就会停在登录页等人（见下面的 wait_for_login），但用户多半
/// 是在群里 @机器人 派的活，此刻人在手机上：他既不知道卡住了，也够不着这台机器。
/// 国内平台登录几乎都是扫码——把那一页发给他，手机一扫就过了，这次采集接着跑完。
///
/// 【边界】只上报，不改任务状态；服务端只私聊发给发起人，绝不进群（二维码等于一把钥匙）。
/// 发不出去也不影响这次等待——人可能就坐在机器前面。
pub struct LoginHelp<'a> {
    pub client: &'a reqwest::Client,
    pub cfg: &'a ExecutorConfig,
    pub task_id: String,
    pub platform: String,
}

/// 服务端认不认得 `action:'need_login'`（领活时它自报 supports）。
///
/// 【为什么要判】用户的服务端和客户端是分别升级的。**旧服务端不认识 action**——
/// 它只会看到「一次没带 ok 的交付」，于是把这条正在等人登录的活判成失败、退避重排。
/// 所以宁可不发：老服务端上这个功能就是没有，而不是把采集搞坏。
fn server_supports_need_login(claim: &serde_json::Value) -> bool {
    claim["supports"]
        .as_array()
        .map(|a| a.iter().any(|v| v.as_str() == Some("need_login")))
        .unwrap_or(false)
}

/// 截一张能过闸的图：服务端 vetScreenshot 卡 150000 字符（WAF 的请求体阈值推出来的），
/// 所以先按 0.7 缩放 + q55 拍，超了再退一档 0.5 + q40；还超就不带图（求助照发）。
async fn login_shot(page: &mut Cdp) -> Option<String> {
    for (scale, quality) in [(0.7_f64, 55_u32), (0.5, 40)] {
        let r = page
            .call(
                "Page.captureScreenshot",
                serde_json::json!({ "format": "jpeg", "quality": quality, "captureBeyondViewport": false, "optimizeForSpeed": true }),
            )
            .await;
        let Ok(v) = r else { return None };
        let Some(b64) = v["data"].as_str() else { return None };
        let url = format!("data:image/jpeg;base64,{b64}");
        if url.len() <= 150_000 { return Some(url); }
        // 缩放交给下一轮：Page.captureScreenshot 不认 scale，只能靠 quality 降；
        // 两档都超说明这一页本来就重（少见），那就不带图
        let _ = scale;
    }
    None
}

/// 上报一次「我卡在登录页了」。不改任务状态，服务端只私聊发给派活的人。
async fn ask_login_help(page: &mut Cdp, help: Option<&LoginHelp<'_>>, page_url: &str) {
    let Some(h) = help else { return };
    let shot = login_shot(page).await;
    let mut body = serde_json::json!({
        "taskId": h.task_id,
        "action": "need_login",
        "url": page_url,
        "platform": h.platform,
        "reason": "采集停在登录页，扫完码我接着采",
    });
    if let Some(s) = shot { body["screenshot"] = serde_json::Value::String(s); }
    let _ = h
        .client
        .post(format!("{}/api/ingest/tasks", h.cfg.base))
        .header("x-beacon-ingest-token", &h.cfg.token)
        .json(&body)
        .send()
        .await;
}

/// 摆出这一页、等用户在**这一页**登录完（两条判据路径共用）。
///
/// 【为什么必须共用】2026-09-04 真机（小红书）：硬信号那条会等，软信号（loggedOut）那条却
/// 直接返回错误，话里却写着「我已经把窗口停在这一页，请登录」——而 execute 收尾时
/// page.close() 又把这一页导航回了 about:blank。用户看到的是一个空白页和一句让他去登录的话。
/// 两条路都走这里，且**要用户登录时绝不清页**（见 close 的 park 参数）。
///
/// `logged_out` 是软信号判据（只有软信号那条路传）：那条路上硬信号本来就没命中，
/// 只看硬信号的话第一眼就是「墙不在了」，等于一秒没等就回去重采、再判一次没登录。
///
/// 返回 true = 他登上了（页面已重新导航回目标页、渲染完毕，可以接着采）。
async fn wait_for_login(page: &mut Cdp, page_url: &str, login_wall: &str, logged_out: Option<&str>, help: Option<&LoginHelp<'_>>) -> bool {
    let _ = page.call("Page.bringToFront", serde_json::json!({})).await;
    // 先把这一页发给派活的人（他多半不在这台机器前面），再开始等
    ask_login_help(page, help, page_url).await;
    let _ = page.eval(BADGE_LOGIN, false).await;
    crate::collect_browser::focus_window();
    wait_until_logged_in(page, page_url, &WallProbe::Page { login_wall, logged_out }).await
}

/// 等登录时拿什么判「墙还在不在」：主页/配方看通用登录墙（外加可选的软信号），创作者后台再叠一层后台探针。
enum WallProbe<'a> {
    Page { login_wall: &'a str, logged_out: Option<&'a str> },
    Backend { login_wall: &'a str, srcs: &'a [String], probe_fn: &'a str },
}

/// 原地看一眼的三种结论。Unknown = 墙不在了，但也认不出这是哪（后台登录后被带去一个不认识的页）：
/// 它够得上「回目标页复判」，够不上「登上了」。
#[derive(PartialEq)]
enum WallState {
    Walled,
    Clear,
    Unknown,
}

/// **原地**判这一页还是不是登录墙——不导航、不刷新、不碰页面上任何东西。
/// None = 这一轮没判成（页面正在跳转、执行上下文没了），调用方当作「还不知道」。
async fn peek_wall(page: &mut Cdp, probe: &WallProbe<'_>) -> Option<WallState> {
    // 页面自己在刷新/跳转的半路上，正文是空的，什么判据都会放行
    let st = page.eval("document.readyState", false).await.ok()?;
    if st.as_str() != Some("complete") { return None; }
    match probe {
        WallProbe::Page { login_wall, logged_out } => {
            let w = page.eval(&format!("({login_wall})()"), false).await.ok()?;
            if w["walled"] == true { return Some(WallState::Walled); }
            if let Some(soft) = logged_out {
                let hit = page.eval(&format!("({soft})()"), false).await.ok()?;
                if hit["loggedOut"] == true { return Some(WallState::Walled); }
            }
            Some(WallState::Clear)
        }
        WallProbe::Backend { login_wall, srcs, probe_fn } => {
            let w = page.eval(&format!("({login_wall})()"), false).await.ok()?;
            if w["walled"] == true { return Some(WallState::Walled); }
            // 原地判意味着同一份文档会被问很多轮——inject_and_probe 只在这份文档里还没有探针时才注入
            let p = inject_and_probe(page, srcs, probe_fn).await.ok()?;
            if p["known"] != true { return Some(WallState::Unknown); }
            Some(if p["login"] == true { WallState::Walled } else { WallState::Clear })
        }
    }
}

/// 等用户在这一页登录完（主页 / 配方 / 创作者后台三条路共用）。
///
/// 【绝不隔几秒就把页面导航一次】2026-09-20 真机（小红书创作服务平台）：用户正在填手机号，
/// 页面「马上又刷新了一次」。原先每轮都 Page.navigate 回目标页再判——目标页又跳回登录页，
/// 等于每 4 秒把他填到一半的表单冲掉一次：手机号填不完，短信验证码等不到，
/// 二维码也是 4 秒一换（私聊发给派活人的那张截图，送到时码已经不是页面上在等的那个了）。
/// 这一页是请他来登录的，登录期间它就是他的，我们只许看。
///
/// 【改成什么】每轮只**原地**看一眼（peek_wall）。登完之后站点要么把他带走、要么原地刷新，
/// 两种情况原地都看得出来；连续 LOGIN_CLEAR_STREAK 轮墙都不在了，才回目标页复判一次。
/// 复判时墙又回来了（他只是点去了站内别的页）就接着原地等，且这种复判有次数上限。
///
/// 返回 true = 登上了，页面已回到目标页并 settle 完。超时返回 false 时页面原样留着，不做最后一次导航。
async fn wait_until_logged_in(page: &mut Cdp, target_url: &str, probe: &WallProbe<'_>) -> bool {
    let deadline = std::time::Instant::now() + Duration::from_secs(LOGIN_WAIT_BUDGET_SECS);
    let mut clear_streak = 0;
    let mut rechecks = 0;
    for _ in 0..LOGIN_WAIT_ROUNDS {
        if std::time::Instant::now() >= deadline { break; }
        tokio::time::sleep(Duration::from_secs(3)).await;
        // 站点自己跳过页的话标识就没了，补上（两段都是幂等的，不动页面别的东西）
        let _ = page.eval(BADGE_ON, false).await;
        let _ = page.eval(BADGE_LOGIN, false).await;
        match peek_wall(page, probe).await {
            Some(WallState::Clear) | Some(WallState::Unknown) => clear_streak += 1,
            _ => { clear_streak = 0; continue; }
        }
        if clear_streak < LOGIN_CLEAR_STREAK || rechecks >= LOGIN_MAX_RECHECKS { continue; }
        clear_streak = 0;
        rechecks += 1;
        // 墙不在了：这时才回目标页——他多半被站点带去了首页，要采的不是那一页
        let _ = page.call("Page.navigate", serde_json::json!({ "url": target_url })).await;
        tokio::time::sleep(Duration::from_millis(1200)).await;
        // settle 里等了重定向落定：没登上的话目标页会整页跳回登录页，得等它跳完再判
        if settle(page).await.is_err() { continue; }
        if peek_wall(page, probe).await == Some(WallState::Clear) {
            return true;
        }
        let _ = page.eval(BADGE_LOGIN, false).await;
    }
    false
}

/// 等一页「真的能用了」：执行上下文起来 → 标识 → readyState=complete → 地址不再跳。三种任务共用。
async fn settle(page: &mut Cdp) -> Result<(), String> {
    page.call("Page.enable", serde_json::json!({})).await?;
    // 【先等执行上下文，再等 readyState】2026-09-04 真机：新开的页在头几秒里
    // Runtime.evaluate 会回「Cannot find default execution context」——页面进程还没把
    // 主世界建好。下面那个 readyState 循环用 unwrap_or_default 把这个错吞掉了，
    // 于是循环空转到超时，然后**登录墙那一行直接把它抛出去**，任务以一个
    // 与真实原因毫不相干的报错判死。判据要落在「上下文能用了」这件事本身上。
    let mut ctx_ready = false;
    for _ in 0..40 {
        if page.eval("1", false).await.is_ok() {
            ctx_ready = true;
            break;
        }
        tokio::time::sleep(Duration::from_millis(500)).await;
    }
    if !ctx_ready {
        return Err("页面一直没准备好（20 秒内拿不到执行上下文）".into());
    }
    // 让用户一眼看出这一页是烽火台在采（只读、不挡操作）
    let _ = page.eval(BADGE_ON, false).await;
    // 等文档到 complete，最多 15 秒；再给渲染 1.5 秒
    for _ in 0..30 {
        let st = page.eval("document.readyState", false).await.unwrap_or_default();
        if st.as_str() == Some("complete") {
            break;
        }
        tokio::time::sleep(Duration::from_millis(500)).await;
    }
    tokio::time::sleep(Duration::from_millis(1500)).await;
    // 【等重定向落定再判登录墙】2026-09-04 真机（小红书）：主页会**整页跳转**到
    // /login?redirectPath=…，而跳转往往发生在第一次 readyState=complete 之后。
    // 不等的话，登录墙判据在旧地址上判，什么都判不出来，于是走到「采到 0 条」那条路，
    // 报出「这个号可能还没发过内容」——与事实完全不符（同一类误导今天已修过三次）。
    // 判据：地址连续 2 秒不再变化，最多再等 8 秒。
    {
        let mut last = page.eval("location.href", false).await.unwrap_or_default();
        let mut stable = 0;
        for _ in 0..8 {
            tokio::time::sleep(Duration::from_secs(1)).await;
            let now = page.eval("location.href", false).await.unwrap_or_default();
            if now == last { stable += 1; } else { stable = 0; last = now; }
            if stable >= 2 { break; }
        }
    }
    Ok(())
}

/// 页面直读兜底（2026-09-16）：解析器认不出/一条没读到时，把页面可见文字与链接原样带回，
/// 由服务端让模型直接从页面内容里读出作品与数字（用户原话「直接在网页上读取对应的信息」）。
/// 页面文字太少（还没渲染完）就不带——那是冷启动第一次失败的典型样子，该走原地重试，不该交给模型读一页空白。
async fn page_read_fallback(page: &mut Cdp, scripts: &serde_json::Value, why: String) -> Result<Outcome, String> {
    let Some(read_fn) = scripts["pageRead"].as_str() else { return Err(why) };
    let Ok(read) = page.eval(&format!("({read_fn})()"), false).await else { return Err(why) };
    let chars = read["text"].as_str().map(|t| t.chars().count()).unwrap_or(0);
    if chars < PAGE_READ_MIN_CHARS {
        return Err(why);
    }
    Ok(Outcome::Parsed(serde_json::json!({ "posts": [], "read": read, "parserError": why })))
}

async fn run_in_page(
    page: &mut Cdp,
    page_url: &str,
    kind: &str,
    login_wall: &str,
    collect: &str,
    read_text: &str,
    scripts: &serde_json::Value,
    help: Option<&LoginHelp<'_>>,
) -> Result<Outcome, String> {
    settle(page).await?;

    let wall = page.eval(&format!("({login_wall})()"), false).await?;
    if wall["walled"] == true {
        let why = wall["why"].as_str().unwrap_or("");
        if wall["kind"] == "login" {
            // 【碰到登录墙要等他登完，不是当场判失败】用户 2026-09-04 的话：「如果有碰到需要登录的时候，
            // 应该等待调试」。当场判死的话，他登完还得回来重新派一次——而登录窗口就是我们弹的，
            // 等在这里天经地义。把窗口摆到他面前，然后每 3 秒**原地**看一眼登录墙还在不在（绝不刷新他正在填的页），最多等几分钟。
            // **只摆页面、只等待，密码永远他自己输**（红线不变）。
            // 两条判据路径共用同一套等待（见 wait_for_login 的说明）
            if !wait_for_login(page, page_url, login_wall, None, help).await {
                return Err(format!("等你在采集浏览器里登录这个平台（{why}），等了几分钟还没登上，这次先停了。那个窗口还停在登录页，登好之后再派一次即可，之后几个月都不用再登。我不会替你输入账号密码。"));
            }
        } else {
            return Err({
            format!("站点这次要求人机验证或提示访问过于频繁（{why}），过一阵再试。我们不会替你过验证码。")
            });
        }
    }

    if kind == "open_and_read" {
        let d = page.eval(&format!("({read_text})()"), false).await?;
        return Ok(Outcome::Read(d));
    }

    for s in scripts["scripts"].as_array().ok_or("脚本包里没有解析器")? {
        if let Some(src) = s.as_str() {
            page.eval_script(src).await?;
        }
    }
    let r = page.eval(&format!("({collect})({{ deep: true }})"), true).await?;
    if let Some(e) = r.get("error").and_then(|e| e.as_str()) {
        let why = match e {
            "no_handle" => "解析器没在这一页认出账号主页（可能没加载完、或站点改版了）".to_string(),
            "parser_missing" => "解析器没装载上".to_string(),
            // 2026-09-04：X 把页面上的语义锚点（data-testid / lang / time / role=group）全拆了，
            // 解析器认得出有推文、却取不到任何一条的内容。如实说「站点改版」，
            // 而不是让上层含混地报「这个号可能还没发过内容」。
            "parser_stale" => "解析器取不到内容：页面上能看到作品，但读不出正文与数据。最常见的原因是**采集浏览器还没登录这个平台**（X 未登录时给的是精简页面，没有可读的结构）——请在「烽火台采集浏览器」窗口里登录一次再派；已经登录仍这样的话，就是站点改版了，等解析器更新（服务端修好当天生效，客户端不用重装）。".to_string(),
            other => other.to_string(),
        };
        // 解析器认不出这一页：页面直读兜底（页面文字够多才带回，否则照旧报错走重试）
        return page_read_fallback(page, scripts, why).await;
    }
    let payload = r.get("payload").cloned().ok_or_else(|| "解析器没返回结果".to_string())?;

    // 【一条都没取到时，先问一句「是不是没登录」】2026-09-04 真机：采集浏览器是全新 profile，
    // 没登录过 X。X 的个人主页在未登录时既没有密码框、地址也不是 /login，登录墙判据因此放行，
    // 解析器取到 0 条，服务端回一句「可能没加载完，或这个号还没发过内容」——
    // 与事实完全不符，而真正该做的事（去采集浏览器里登一次）一个字都没提。
    //
    // 这个软信号只在「本来就没东西可采」时才问，误伤不了任何一次成功的采集（见 LOGGED_OUT_FN 的说明）。
    let empty = payload.get("posts").and_then(|p| p.as_array()).map(|a| a.is_empty()).unwrap_or(false);
    if empty {
        if let Some(logged_out) = scripts["loggedOut"].as_str() {
            if let Ok(v) = page.eval(&format!("({logged_out})()"), false).await {
                if v["loggedOut"] == true {
                    let why = v["why"].as_str().unwrap_or("");
                    // 软信号也要等他登完（用户 2026-09-04：「碰到需要登录的时候应该等待」）。
                    // 登上之后重跑一遍解析，别让他白登一次还要再派。
                    if wait_for_login(page, page_url, login_wall, Some(logged_out), help).await {
                        for src in scripts["scripts"].as_array().into_iter().flatten() {
                            if let Some(code) = src.as_str() { let _ = page.eval_script(code).await; }
                        }
                        if let Ok(again) = page.eval(&format!("({collect})({{ deep: true }})"), true).await {
                            if let Some(p2) = again.get("payload").cloned() {
                                return Ok(Outcome::Parsed(p2));
                            }
                        }
                    }
                    return Err(format!(
                        "采集浏览器还没登录这个平台（{why}），所以读不到你的内容。那个「烽火台采集浏览器」窗口**还停在这一页**——请在它里面登录（不是你日常的 Chrome），登完再派一次即可，之后几个月都不用再登。我不会替你输入账号密码。"
                    ));
                }
            }
        }
        // 登着、页面也有内容、解析器却一条没读到：页面直读兜底（改版了/新布局），服务端让模型从页面文字里读
        return page_read_fallback(page, scripts, "主页上能看到内容，但解析器一条作品都没读到（可能站点改版了）".to_string()).await;
    }
    Ok(Outcome::Parsed(payload))
}

/// 注入后台脚本并问探针：这一页是哪个后台、停在登录页没有、该走哪几站。
///
/// 【这份文档里已经有探针就不再注入】common.js 顶层有 const，同一份文档注入第二遍会抛
/// 「Identifier has already been declared」。等登录那条路登上之后页面已经注入过一次
///（peek_wall 复判时注的），这里原样再注一遍就会把一次本来成功的登录判成「注入解析器失败」。
async fn inject_and_probe(page: &mut Cdp, srcs: &[String], probe_fn: &str) -> Result<serde_json::Value, String> {
    let has = page.eval("typeof globalThis.__beaconBackendProbe === 'function'", false).await.unwrap_or_default();
    if has != true {
        for s in srcs {
            page.eval_script(s).await?;
        }
    }
    page.eval(&format!("({probe_fn})()"), false).await
}

/// 创作者后台：等用户在**这一页**登录完（与 wait_for_login 同一套摆前台 + 原地等，见 wait_until_logged_in，
/// 只是判据换成后台探针 + 通用登录墙两条一起看）。返回 true = 登上了。
async fn wait_for_backend_login(page: &mut Cdp, entry_url: &str, srcs: &[String], probe_fn: &str, login_wall: &str, help: Option<&LoginHelp<'_>>) -> bool {
    let _ = page.call("Page.bringToFront", serde_json::json!({})).await;
    // 创作者后台是最常撞登录墙、也最值得把那一页发出去的一类：扫完码这次就能把完播率、
    // 粉丝画像读回来，而这些数字只有后台才有
    ask_login_help(page, help, entry_url).await;
    let _ = page.eval(BADGE_LOGIN, false).await;
    crate::collect_browser::focus_window();
    wait_until_logged_in(page, entry_url, &WallProbe::Backend { login_wall, srcs, probe_fn }).await
}

/// 创作者后台回填（2026-09-16）：入口 → 探针 → 逐站导航、注入、读数 → 合并交回。
/// 脚本是插件那份 self-backend.js（服务端 /api/ingest/executor?kind=collect_self_backend 下发），
/// 站内走哪几页由它的 autoRoutes 算——与插件那条路同一套判据，只是「问 SW 下一站」换成了这里自己数。
/// 只读、不点、不填；未登录就把窗口摆到用户面前等他登（密码永远他自己输）。
async fn run_backend(page: &mut Cdp, entry_url: &str, login_wall: &str, scripts: &serde_json::Value, help: Option<&LoginHelp<'_>>) -> Result<Outcome, String> {
    let probe_fn = scripts["backendProbe"].as_str().ok_or("脚本包里没有后台探针")?;
    let collect_fn = scripts["backendCollect"].as_str().ok_or("脚本包里没有后台读数函数")?;
    let srcs: Vec<String> = scripts["scripts"]
        .as_array()
        .ok_or("脚本包里没有后台脚本")?
        .iter()
        .filter_map(|s| s.as_str().map(|x| x.to_string()))
        .collect();
    if srcs.is_empty() {
        return Err("脚本包里没有后台脚本".into());
    }
    settle(page).await?;
    let generic = page.eval(&format!("({login_wall})()"), false).await.unwrap_or_default();
    if generic["walled"] == true && generic["kind"] != "login" {
        let why = generic["why"].as_str().unwrap_or("");
        return Err(format!("站点这次要求人机验证或提示访问过于频繁（{why}），过一阵再试。我们不会替你过验证码。"));
    }
    let mut probe = inject_and_probe(page, &srcs, probe_fn).await?;
    if probe["login"] == true || (generic["walled"] == true && generic["kind"] == "login") {
        if !wait_for_backend_login(page, entry_url, &srcs, probe_fn, login_wall, help).await {
            return Err("等你在采集浏览器里登录这个创作者后台，等了几分钟还没登上，这次先停了。那个窗口还停在登录页，登好之后再派一次即可，之后几个月都不用再登。我不会替你输入账号密码。".into());
        }
        probe = inject_and_probe(page, &srcs, probe_fn).await?;
    }
    if probe["known"] != true {
        let cur = page.eval("location.href", false).await.unwrap_or_default();
        return Err(format!("打开创作者后台后被带到了一个不认识的页面（{}），没法读数", cur.as_str().unwrap_or("?").chars().take(120).collect::<String>()));
    }
    let routes: Vec<String> = probe["routes"]
        .as_array()
        .map(|a| a.iter().filter_map(|r| r.as_str().map(|x| x.to_string())).collect())
        .unwrap_or_default();
    if routes.is_empty() {
        let reason = probe["noRoutes"]["reason"].as_str().unwrap_or("创作者后台里没找到「作品数据/内容管理」页的入口，这次没读到");
        let need_login = probe["noRoutes"]["needLogin"] == true;
        return Err(if need_login { format!("{reason}（请在采集浏览器里登录后再派）") } else { reason.to_string() });
    }

    // 逐站读；作品按 platformItemId 去重（先到者优先），账号级块取第一份非空
    let mut posts: Vec<serde_json::Value> = Vec::new();
    let mut seen: std::collections::HashSet<String> = std::collections::HashSet::new();
    let mut daily: Option<serde_json::Value> = None;
    let mut audience: Option<serde_json::Value> = None;
    let mut walked: Vec<String> = Vec::new();
    for r in routes.iter().take(BACKEND_MAX_ROUTES) {
        if page.call("Page.navigate", serde_json::json!({ "url": r })).await.is_err() { continue; }
        if settle(page).await.is_err() { continue; }
        for s in &srcs { let _ = page.eval_script(s).await; }
        walked.push(r.clone());
        let Ok(got) = page.eval(&format!("({collect_fn})()"), true).await else { continue };
        let Some(p) = got.get("payload") else { continue };
        if let Some(arr) = p["posts"].as_array() {
            for post in arr {
                let id = post["platformItemId"].as_str().unwrap_or("").to_string();
                if id.is_empty() || !seen.insert(id) { continue; }
                posts.push(post.clone());
                if posts.len() >= 50 { break; }
            }
        }
        if daily.is_none() && p["dailyStats"].as_array().map(|a| !a.is_empty()).unwrap_or(false) { daily = Some(p["dailyStats"].clone()); }
        if audience.is_none() && !p["audience"].is_null() { audience = Some(p["audience"].clone()); }
    }
    if posts.is_empty() && daily.is_none() && audience.is_none() {
        return Err("创作者后台的作品数据页上一行都没读到（可能页面改版了、列表还没出数，或这个号还没发过内容）".into());
    }
    let platform = probe["platform"].as_str().unwrap_or("").to_string();
    let mut backend = serde_json::json!({ "platform": platform, "handle": "self", "posts": posts, "routes": walked });
    if let Some(d) = daily { backend["dailyStats"] = d; }
    if let Some(a) = audience { backend["audience"] = a; }
    Ok(Outcome::Parsed(serde_json::json!({ "backend": backend })))
}

/// 按配方采一页（2026-09-16）：规则/选项由服务端随脚本包给（recipe），页面里跑的是插件那份 recipe-run.js
/// 原样包一层（recipeRun）。三种结局（scrape / learn / stale）与页面直读一起原样交回，学习与映射在服务端。
async fn run_recipe(page: &mut Cdp, page_url: &str, login_wall: &str, scripts: &serde_json::Value, help: Option<&LoginHelp<'_>>) -> Result<Outcome, String> {
    let run_fn = scripts["recipeRun"].as_str().ok_or("脚本包里没有配方执行器")?;
    let ready_fn = scripts["recipeReady"].as_str().unwrap_or("() => true");
    let recipe = scripts["recipe"].clone();
    if recipe.is_null() {
        return Err("脚本包里没有这个平台的配方".into());
    }
    settle(page).await?;
    let wall = page.eval(&format!("({login_wall})()"), false).await?;
    if wall["walled"] == true {
        let why = wall["why"].as_str().unwrap_or("");
        if wall["kind"] == "login" {
            if !wait_for_login(page, page_url, login_wall, None, help).await {
                return Err(format!("等你在采集浏览器里登录这个平台（{why}），等了几分钟还没登上，这次先停了。那个窗口还停在登录页，登好之后再派一次即可，之后几个月都不用再登。我不会替你输入账号密码。"));
            }
        } else {
            return Err(format!("站点这次要求人机验证或提示访问过于频繁（{why}），过一阵再试。我们不会替你过验证码。"));
        }
    }
    // 配方指定的就绪选择器：等到它出现（最多 20 秒），否则抓到的是骨架屏
    let sel = recipe["options"]["readySelector"].as_str().unwrap_or("").to_string();
    for _ in 0..20 {
        let ok = page.eval(&format!("({ready_fn})({})", serde_json::Value::String(sel.clone())), false).await.unwrap_or(serde_json::json!(true));
        if ok == true { break; }
        tokio::time::sleep(Duration::from_secs(1)).await;
    }
    let outcome = page.eval(&format!("({run_fn})({recipe})"), false).await?;
    let read = match scripts["pageRead"].as_str() {
        Some(f) => page.eval(&format!("({f})()"), false).await.unwrap_or(serde_json::Value::Null),
        None => serde_json::Value::Null,
    };
    let cur = page.eval("location.href", false).await.unwrap_or_default();
    Ok(Outcome::Parsed(serde_json::json!({ "recipe": outcome, "read": read, "url": cur })))
}

/// 极简 CDP 会话：只用到 Page.enable / Runtime.evaluate 两个方法，不引整套客户端库。
struct Cdp {
    ws: tokio_tungstenite::WebSocketStream<tokio_tungstenite::MaybeTlsStream<tokio::net::TcpStream>>,
    target_id: String,
    next: u64,
}

impl Cdp {
    /// 拿到一页并导航到 url：**复用上次留下的空白页**，没有才新开。
    ///
    /// 【为什么复用而不是每次新开（2026-09-04 真机）】原先每个任务 PUT /json/new 开一页、
    /// 采完 /json/close 关掉——关的是最后一页时整个窗口跟着没了，下个任务再拉起浏览器，
    /// 用户看到的就是「采集浏览器反复开、关、开」。对目标平台来说，同一台机器一个新窗口接一个
    /// 新窗口地打开同一主页，也正是最像脚本的行为。
    /// 现在：采完把这一页导航到 about:blank 留着；下次先在 /json/list 里找这页 about:blank 复用。
    ///
    /// 【关于「绝不枚举已有标签」】那条红线说的是**用户日常的 Chrome**（里面是他的隐私）。
    /// 这里 list 的是我们自己起的采集专用浏览器（独立 profile、只有我们开的页），
    /// 而且只挑 url 恰好是 about:blank 的那一页——用户自己在这个浏览器里开的登录页等一律不碰。
    async fn open(app: &AppHandle, url: &str) -> Result<Cdp, String> {
        let client = reqwest::Client::builder().timeout(Duration::from_secs(10)).build().map_err(|e| e.to_string())?;
        // ① 只找**我们自己上次留下的那一页**，而且它必须仍停在 about:blank。
        //    绝不按 url 去认领任意一个空白页——用户为了登录平台就在这个浏览器里操作，
        //    抢走他正在用的标签会让他永远登不完（2026-09-04 真机，见 ExecutorState::parked）。
        let want = app
            .try_state::<ExecutorState>()
            .and_then(|st| st.parked.lock().ok().and_then(|g| g.clone()));
        let mut picked: Option<serde_json::Value> = None;
        if let Some(id) = want.as_deref() {
            if let Ok(resp) = client.get(format!("{CDP_HTTP}/json/list")).send().await {
                if let Ok(list) = resp.json::<serde_json::Value>().await {
                    if let Some(arr) = list.as_array() {
                        // 只按 id 认自己那一页；不再要求它停在 about:blank——
                        // 让用户登录时我们会把它留在登录页上，下次正该复用它（他就是在这一页登的）。
                        picked = arr.iter().find(|t| t["type"] == "page" && t["id"] == id).cloned();
                    }
                }
            }
        }
        // ② 没有就新开一页（PUT /json/new 是 Chrome ≥ 96 的写法；GET 会被拒）
        let v: serde_json::Value = match picked {
            Some(v) => v,
            None => client
                .put(format!("{CDP_HTTP}/json/new?about:blank"))
                .send()
                .await
                .map_err(|e| format!("连不上本机浏览器（{CDP_HTTP}）：{e}"))?
                .json()
                .await
                .map_err(|e| format!("浏览器回应不是 JSON：{e}"))?,
        };
        let ws_url = v["webSocketDebuggerUrl"].as_str().ok_or("浏览器没给调试通道")?.to_string();
        let target_id = v["id"].as_str().unwrap_or("").to_string();
        let (ws, _) = tokio_tungstenite::connect_async(&ws_url).await.map_err(|e| format!("连不上页面的调试通道：{e}"))?;
        let mut page = Cdp { ws, target_id, next: 0 };
        // 【必须看 errorText】CDP 的 Page.navigate 在导航失败时返回的仍是一个**成功的命令响应**，
        // 失败藏在 result.errorText 里（net::ERR_NAME_NOT_RESOLVED / ERR_CONNECTION_TIMED_OUT …）。
        // 丢掉它的话，「这台机器根本连不上目标站点」会一路走到解析那一步，
        // 最后报成「解析器认不出这一页 / 站点改版了」——与真实原因毫不相干（2026-09-04 审计查出）。
        let r = page.call("Page.navigate", serde_json::json!({ "url": url })).await?;
        if let Some(err) = r.get("errorText").and_then(|e| e.as_str()) {
            if !err.is_empty() {
                return Err(format!("打不开这个网址（{err}）。多半是这台电脑连不上该站点（网络/代理/DNS），与采集本身无关。"));
            }
        }
        Ok(page)
    }

    async fn call(&mut self, method: &str, params: serde_json::Value) -> Result<serde_json::Value, String> {
        self.next += 1;
        let id = self.next;
        let msg = serde_json::json!({ "id": id, "method": method, "params": params });
        self.ws.send(Message::Text(msg.to_string().into())).await.map_err(|e| format!("发不出调试命令：{e}"))?;
        let deadline = tokio::time::Instant::now() + Duration::from_secs(45);
        loop {
            let next = tokio::time::timeout_at(deadline, self.ws.next()).await.map_err(|_| format!("{method} 45 秒没回应"))?;
            let Some(frame) = next else { return Err("调试通道断了".into()) };
            let frame = frame.map_err(|e| format!("调试通道出错：{e}"))?;
            let Message::Text(t) = frame else { continue };
            let Ok(v) = serde_json::from_str::<serde_json::Value>(&t) else { continue };
            if v["id"] == id {
                if let Some(e) = v.get("error") {
                    return Err(format!("{method} 失败：{}", e["message"].as_str().unwrap_or("?")));
                }
                return Ok(v["result"].clone());
            }
            // 其它都是事件，忽略
        }
    }

    /// 求值并把结果按值取回；await_promise 给异步的采集函数用。页面抛异常 → Err。
    async fn eval(&mut self, expression: &str, await_promise: bool) -> Result<serde_json::Value, String> {
        let r = self
            .call(
                "Runtime.evaluate",
                serde_json::json!({ "expression": expression, "returnByValue": true, "awaitPromise": await_promise }),
            )
            .await?;
        if let Some(ex) = r.get("exceptionDetails") {
            let text = ex["exception"]["description"].as_str().or(ex["text"].as_str()).unwrap_or("页面脚本抛了异常");
            return Err(text.chars().take(200).collect());
        }
        Ok(r["result"]["value"].clone())
    }

    /// 注入一段脚本（解析器）：不取返回值，只看有没有抛。
    async fn eval_script(&mut self, src: &str) -> Result<(), String> {
        let r = self
            .call("Runtime.evaluate", serde_json::json!({ "expression": src, "returnByValue": false }))
            .await?;
        if let Some(ex) = r.get("exceptionDetails") {
            let text = ex["exception"]["description"].as_str().or(ex["text"].as_str()).unwrap_or("解析器脚本抛了异常");
            return Err(format!("注入解析器失败：{}", text.chars().take(200).collect::<String>()));
        }
        Ok(())
    }

    /// 用完不关页：导航到 about:blank 留着给下次复用（见 open 的说明），再断开调试通道。
    /// 页留着窗口就在，浏览器不会「采一次关一次」。
    /// park=true：把页导航回 about:blank 停靠；park=false：页面原样留着（用户要在上面登录）。
    /// **两种情况都把这一页记下来**——下次任务复用它。留着登录页不记的话，下一个任务会另开一页，
    /// 登录页越堆越多（2026-09-04 真机堆到 5 个）。
    async fn close_keeping(mut self, app: &AppHandle, park: bool) {
        if park {
            let _ = self.call("Page.navigate", serde_json::json!({ "url": "about:blank" })).await;
        }
        if let Some(st) = app.try_state::<ExecutorState>() {
            if let Ok(mut g) = st.parked.lock() {
                *g = Some(self.target_id.clone());
            }
        }
        let _ = self.ws.close(None).await;
    }
}
