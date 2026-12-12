package api

// 日历节点表与常青公式：从 TS lib/topic/sources/calendar.ts、evergreen.ts 逐条移植，
// 改这张表 = 改产品供给，须与 TS 源同步 review（LUNAR 表覆盖 2026/2027，表外年份跳过不外推）。

type calRule struct {
	Kind                     string
	Month, Day, Weekday, Nth int
}
type calNode struct {
	Key, Name, Topic, Why string
	Rule                  calRule
	LeadDays              int
	Importance            float64
}

var lunarTable = map[string]map[int][2]int{
	"cny":        {2026: {2, 17}, 2027: {2, 6}},
	"lantern":    {2026: {3, 3}, 2027: {2, 20}},
	"qingming":   {2026: {4, 5}, 2027: {4, 5}},
	"dragonboat": {2026: {6, 19}, 2027: {6, 9}},
	"qixi":       {2026: {8, 19}, 2027: {8, 8}},
	"midautumn":  {2026: {9, 25}, 2027: {9, 15}},
	"chongyang":  {2026: {10, 18}, 2027: {10, 8}},
	"dongzhi":    {2026: {12, 22}, 2027: {12, 22}},
}

var calendarNodes = []calNode{
	{Key: "sales618", Name: "618 大促", Rule: calRule{Kind: "fixed", Month: 6, Day: 18}, LeadDays: 21, Importance: 0.9, Topic: "618 期间，{n}相关的东西到底值不值得买", Why: "年中最大消费决策窗口，带货与测评类内容的搜索量在前两周就开始爬升"},
	{Key: "sales1111", Name: "双11", Rule: calRule{Kind: "fixed", Month: 11, Day: 11}, LeadDays: 24, Importance: 0.95, Topic: "双11 前，{n}怎么挑不踩坑", Why: "全年最大消费决策窗口，比价与避坑类内容提前两三周就有流量"},
	{Key: "sales1212", Name: "双12", Rule: calRule{Kind: "fixed", Month: 12, Day: 12}, LeadDays: 12, Importance: 0.6, Topic: "双12 补货清单：{n}这几样值得囤", Why: "双11 漏买的补位窗口，决策周期短、转化快"},
	{Key: "newyeargoods", Name: "年货节", Rule: calRule{Kind: "fixed", Month: 1, Day: 15}, LeadDays: 20, Importance: 0.7, Topic: "年货节，{n}相关的年货怎么备", Why: "春节前的集中采购期，礼品与囤货类内容需求集中爆发"},
	{Key: "gaokao", Name: "高考", Rule: calRule{Kind: "fixed", Month: 6, Day: 7}, LeadDays: 14, Importance: 0.85, Topic: "高考这几天，{n}这个角度想聊聊", Why: "全民关注度最高的固定事件之一，几乎每个赛道都能找到关联切口"},
	{Key: "zhiyuan", Name: "高考志愿填报", Rule: calRule{Kind: "fixed", Month: 6, Day: 25}, LeadDays: 10, Importance: 0.8, Topic: "报志愿这件事，{n}行业的真实情况是这样", Why: "志愿季的行业科普有极强搜索意图，且能沉淀成长期被检索的内容"},
	{Key: "schoolstart", Name: "秋季开学季", Rule: calRule{Kind: "fixed", Month: 9, Day: 1}, LeadDays: 14, Importance: 0.7, Topic: "开学季，刚入门{n}该准备什么", Why: "新人集中涌入的时点，入门向内容的转粉效率全年最高"},
	{Key: "schoolstart2", Name: "春季开学季", Rule: calRule{Kind: "fixed", Month: 3, Day: 1}, LeadDays: 10, Importance: 0.5, Topic: "新学期开始，{n}怎么重新起步", Why: "规模小于秋季但同样是「重新开始」的心理节点"},
	{Key: "graduation", Name: "毕业季", Rule: calRule{Kind: "fixed", Month: 6, Day: 20}, LeadDays: 21, Importance: 0.7, Topic: "毕业季，关于{n}我想对刚出校门的人说", Why: "身份转换期的迷茫最强，建议类内容的收藏与转发率高"},
	{Key: "kaoyan", Name: "考研", Rule: calRule{Kind: "fixed", Month: 12, Day: 21}, LeadDays: 14, Importance: 0.6, Topic: "考研前后，{n}这条路值不值得走", Why: "选择焦虑集中期，「另一条路」类内容有天然受众"},
	{Key: "jinsanyinsi", Name: "金三银四跳槽季", Rule: calRule{Kind: "fixed", Month: 3, Day: 5}, LeadDays: 14, Importance: 0.7, Topic: "跳槽季，{n}这行现在什么情况", Why: "春季求职高峰，行业现状与面试类内容需求集中"},
	{Key: "jiujinshiyin", Name: "金九银十跳槽季", Rule: calRule{Kind: "fixed", Month: 9, Day: 5}, LeadDays: 14, Importance: 0.6, Topic: "秋招季，{n}的机会在哪里", Why: "秋季求职高峰，与春季同源但受众更偏应届"},
	{Key: "summervacation", Name: "暑假季", Rule: calRule{Kind: "fixed", Month: 7, Day: 10}, LeadDays: 21, Importance: 0.65, Topic: "暑假这两个月，{n}可以怎么安排", Why: "学生与家庭在线时长全年峰值，长内容与系统性内容的最好窗口"},
	{Key: "summerpeak", Name: "暑期档", Rule: calRule{Kind: "fixed", Month: 8, Day: 1}, LeadDays: 20, Importance: 0.6, Topic: "暑期档正热，{n}这个角度值得聊", Why: "影视、出游、消费同时进入高峰，蹭势的切口最多"},
	{Key: "consumerday", Name: "315 消费者权益日", Rule: calRule{Kind: "fixed", Month: 3, Day: 15}, LeadDays: 12, Importance: 0.65, Topic: "315 前后，{n}行业里那些坑该说清楚了", Why: "维权与避坑话题的年度高峰，测评类内容公信力最容易建立"},
	{Key: "may20", Name: "520", Rule: calRule{Kind: "fixed", Month: 5, Day: 20}, LeadDays: 10, Importance: 0.5, Topic: "520，{n}相关的送礼与心意", Why: "网络情人节，礼品消费意图明确、决策周期短"},
	{Key: "halloween", Name: "万圣节", Rule: calRule{Kind: "fixed", Month: 10, Day: 31}, LeadDays: 10, Importance: 0.4, Topic: "万圣节，{n}可以玩点不一样的", Why: "年轻受众的年度玩梗窗口，妆造与创意形式容易出圈"},
	{Key: "thanksgiving", Name: "感恩节 / 黑五购物季", Rule: calRule{Kind: "nth", Month: 11, Weekday: 4, Nth: 4}, LeadDays: 14, Importance: 0.5, Topic: "黑五前后，{n}值得关注的几件事", Why: "跨境与折扣季窗口，也是感恩向个人叙事的天然时点"},
	{Key: "yearend", Name: "年终总结季", Rule: calRule{Kind: "fixed", Month: 12, Day: 25}, LeadDays: 18, Importance: 0.75, Topic: "今年在{n}上，我做对和做错的几件事", Why: "年终复盘是全年互动率最高的内容形态之一，真实感强、争议小"},
	{Key: "newyearplan", Name: "新年计划季", Rule: calRule{Kind: "fixed", Month: 1, Day: 1}, LeadDays: 10, Importance: 0.7, Topic: "新的一年，{n}我打算这么做", Why: "「重新开始」的心理峰值，计划类与方法论内容承接力最强"},
	{Key: "midyear", Name: "年中复盘", Rule: calRule{Kind: "fixed", Month: 7, Day: 1}, LeadDays: 7, Importance: 0.4, Topic: "半年过去了，{n}这半年的变化", Why: "规模小于年终，但适合做「进度对账」型内容"},
	{Key: "cny", Name: "春节", Rule: calRule{Kind: "table"}, LeadDays: 21, Importance: 0.9, Topic: "过年这几天，聊聊{n}绕不开的那些事", Why: "全年最长的集中在线时段，家庭话题与年度总结都能挂靠"},
	{Key: "lantern", Name: "元宵节", Rule: calRule{Kind: "table"}, LeadDays: 7, Importance: 0.4, Topic: "元宵节，{n}这个角度的一点想法", Why: "春节长尾的收口节点，轻量内容即可"},
	{Key: "qingming", Name: "清明", Rule: calRule{Kind: "table"}, LeadDays: 7, Importance: 0.4, Topic: "清明假期，{n}相关的安排", Why: "短假期出行与怀旧话题，注意肃穆语境、避免娱乐化表达"},
	{Key: "dragonboat", Name: "端午", Rule: calRule{Kind: "table"}, LeadDays: 10, Importance: 0.5, Topic: "端午假期，{n}可以怎么安排", Why: "年中第一个三天假，出行与休闲类内容有窗口"},
	{Key: "qixi", Name: "七夕", Rule: calRule{Kind: "table"}, LeadDays: 10, Importance: 0.6, Topic: "七夕，{n}相关的送礼与选择", Why: "礼品与情感话题的集中消费窗口，转化意图明确"},
	{Key: "midautumn", Name: "中秋", Rule: calRule{Kind: "table"}, LeadDays: 14, Importance: 0.6, Topic: "中秋前后，{n}这件事想说说", Why: "团圆与送礼双主题，礼品类与情感类内容都能挂靠"},
	{Key: "chongyang", Name: "重阳", Rule: calRule{Kind: "table"}, LeadDays: 7, Importance: 0.35, Topic: "重阳节，{n}与长辈有关的那部分", Why: "银发话题的年度窗口，适合做代际视角内容"},
	{Key: "dongzhi", Name: "冬至", Rule: calRule{Kind: "table"}, LeadDays: 5, Importance: 0.3, Topic: "冬至了，{n}在这个季节的变化", Why: "轻量民俗节点，适合做节气向的日常内容"},
	{Key: "valentine", Name: "情人节", Rule: calRule{Kind: "fixed", Month: 2, Day: 14}, LeadDays: 12, Importance: 0.6, Topic: "情人节，{n}相关的送礼思路", Why: "礼品消费窗口，与七夕形成年度两次高峰"},
	{Key: "womensday", Name: "三八节", Rule: calRule{Kind: "fixed", Month: 3, Day: 8}, LeadDays: 10, Importance: 0.6, Topic: "三八节，从{n}聊聊女性视角", Why: "女性向消费与议题双热点，注意避免刻板表达"},
	{Key: "labour", Name: "五一假期", Rule: calRule{Kind: "fixed", Month: 5, Day: 1}, LeadDays: 14, Importance: 0.6, Topic: "五一假期，{n}可以怎么安排", Why: "上半年最长假期，出行与休闲内容的最大窗口"},
	{Key: "childrensday", Name: "六一儿童节", Rule: calRule{Kind: "fixed", Month: 6, Day: 1}, LeadDays: 10, Importance: 0.5, Topic: "六一，从{n}的角度看童年这件事", Why: "亲子与怀旧双入口，成人向账号也能借童年视角切入"},
	{Key: "teachersday", Name: "教师节", Rule: calRule{Kind: "fixed", Month: 9, Day: 10}, LeadDays: 7, Importance: 0.35, Topic: "教师节，说说在{n}这条路上教过我的人", Why: "感恩向叙事，适合做人物与个人故事型内容"},
	{Key: "nationalday", Name: "国庆假期", Rule: calRule{Kind: "fixed", Month: 10, Day: 1}, LeadDays: 18, Importance: 0.75, Topic: "国庆长假，{n}这件事怎么安排", Why: "全年最长假期之一，出行、囤内容、慢节奏话题都有空间"},
	{Key: "christmas", Name: "圣诞", Rule: calRule{Kind: "fixed", Month: 12, Day: 25}, LeadDays: 10, Importance: 0.45, Topic: "圣诞季，{n}相关的礼物与仪式感", Why: "年轻受众的送礼窗口，与年终总结季重叠可合并规划"},
	{Key: "mothersday", Name: "母亲节", Rule: calRule{Kind: "nth", Month: 5, Weekday: 0, Nth: 2}, LeadDays: 10, Importance: 0.6, Topic: "母亲节，{n}这件事和妈妈有关的一面", Why: "情感与送礼双窗口，真实家庭故事的传播效率极高"},
	{Key: "fathersday", Name: "父亲节", Rule: calRule{Kind: "nth", Month: 6, Weekday: 0, Nth: 3}, LeadDays: 10, Importance: 0.45, Topic: "父亲节，说说{n}这条路上父亲的影响", Why: "规模小于母亲节，但个人叙事的差异化空间更大"},
}
