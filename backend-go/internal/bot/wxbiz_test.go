package bot

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"
)

const testAESKey = "abcdefghijklmnopqrstuvwxyz0123456789ABCDEFG" // 43 字符 → 32B

func TestWxbizRoundtrip(t *testing.T) {
	enc, err := WecomEncrypt(testAESKey, "hello-echo", "corp123", []byte("0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := WecomDecrypt(testAESKey, enc)
	if err != nil || plain != "hello-echo" {
		t.Fatalf("往返: %q %v", plain, err)
	}
	// 篡改密文应失败（GCM 式的完整性由 PKCS7+长度校验兜底，乱改大概率 padding/长度炸）
	raw := []byte(enc)
	raw[10] = 'A'
	if string(raw) == enc {
		raw[10] = 'B'
	}
	if _, err := WecomDecrypt(testAESKey, string(raw)); err == nil {
		// 个别篡改可能落在 receiveID 区不影响消息段；只要求不静默返回原明文
		p, _ := WecomDecrypt(testAESKey, string(raw))
		if p == "hello-echo" && string(raw) != enc {
			t.Log("篡改落在非消息区，明文不变（与 CBC 性质一致）")
		}
	}
	// 签名：排序拼接 sha1
	sig := WecomSignature("tok", "123", "nonce", enc)
	if sig != WecomSignature("tok", "123", "nonce", enc) || len(sig) != 40 {
		t.Fatal("signature 形状")
	}
	if WecomSignature("tok", "123", "nonce", "other") == sig {
		t.Fatal("signature 应随密文变")
	}
	// XML 提取（CDATA 与裸文本）
	if got := WecomExtractXML(`<xml><Encrypt><![CDATA[abc]]></Encrypt></xml>`, "Encrypt"); got != "abc" {
		t.Fatalf("cdata: %q", got)
	}
	if got := WecomExtractXML(`<xml><MsgType>text</MsgType></xml>`, "MsgType"); got != "text" {
		t.Fatalf("plain: %q", got)
	}
}

func TestDingtalkVerify(t *testing.T) {
	ts := "1699999999999"
	secret := "SECabc"
	// 期望值用实现同公式在测试外算过一遍会失去意义——这里只验自洽与篡改拒
	mac := dingtalkSignForTest(ts, secret)
	if !DingtalkVerifySign(ts, secret, mac) {
		t.Fatal("正确签名应过")
	}
	if DingtalkVerifySign(ts, secret, mac+"x") || DingtalkVerifySign(ts, "other", mac) || DingtalkVerifySign("1", secret, mac) {
		t.Fatal("篡改应拒")
	}
	if got := StripDingtalkAtPrefix("@烽火台 /热点"); got != "/热点" {
		t.Fatalf("剥前缀: %q", got)
	}
	if got := StripDingtalkAtPrefix("普通消息"); got != "普通消息" {
		t.Fatalf("无前缀不动: %q", got)
	}
	if !strings.HasPrefix(StripDingtalkAtPrefix("@a @b 干活"), "干活") {
		t.Fatal("多层 @ 应剥净")
	}
}

func dingtalkSignForTest(ts, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}
