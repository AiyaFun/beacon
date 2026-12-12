package pay

import (
	"encoding/base64"
	"strings"
	"testing"
)

// 微信支付官方公开发布的测试商户私钥（官方文档内嵌，仅供签名对拍，非真实凭证）。
const officialTestKey = `-----BEGIN PRIVATE KEY-----
MIIEvAIBADANBgkqhkiG9w0BAQEFAASCBKYwggSiAgEAAoIBAQCm2mb6q8gMKH/3
CNTbpJAIrbqiBiQGEOtjGcBrDYltsGynWgNscqT7WvfzU14FQbYcQUC5T4Wvva7m
i3fIp3OgX8VqMDNA0qebnr38Pe6kqiLyZgFpJPXlSKDyPyqhRbVTbXssvSMQeVKc
dXeVxoNNeoOlNFHgF/P0io6AmAVnz+hN8SiZKuOsth5/zUTLGvtkgxBcQooQrtXh
RcpLT798OyIb9xeJ2HO3xRtMv2+perEzb4gMibI74UBz+2QEbnkubPE+2jU2rRZu
dnNEz/BPOt3Qj/w2V6/G0VumGDh6+UeMU0jv4aupHztWITC4Akn0l7lBCNy3lgl8
VFaJnkIxAgMBAAECggEAYGL8aESB7NwciDWW2UdoWUsa7GxFtSdjAz2mFXGdeTsY
mVh7b9OOkRGM+Qio4LqEHDBp1mMk5E/cUJwy1zw8pGGO5nfvs7u9TT3XnHaefIs4
YvUgTYAneIuLRkXNN5rQU+CD7mVYczTSz0Vgjqo9wa1LjUz7G0xbBmJgTdMEFGJs
eJjy6AbJo0CGIwp6HJbTm4CmOUgXnnDAIbEGTIRImkZFH/rzneIeR7oZ77FVwxr1
CZB2gfRCov/yRPbw8vnryYkmvQ7D/ze3j5097vRg/MoDGBSdoOwcmo75vyofr0AS
zytMjmHYyifqkf5slPropSiJeGf4p/7gtKyF6dE/XQKBgQDVAlJ+4U5ZVGOuDc3+
sAhz8CTzgFNlq9vKuSoFK6hOz2L+cwj+E7NXGkOe2DsHHZNy2Xqxk7caKhPEp1z9
hhpMpyLVMoFt6CKemyoRBWDCQwLLwem9SZF/IAyovBkLiH36P42Jm26gUkNMKC/5
Zhtqxf6RZgRQzbVudJi47vIRCwKBgQDIh0+v27Oo+DM3fhObH4I1NrXpWOEGH7OQ
G1dEsMuFYF4hjGhg0kBEP3w9vVdl2+mRllZKTsx9oqjb8OibPLLIH8xsdbAB0WLf
JvjLu4wl/ILUzN1RI03dWnnv2EnEeQn6c3hizvrJ9wR5U4ue9RPVnQooJ0hZF1PU
uCL5fWK3MwKBgElReU/PAYbh80WP3t3Rfbdaa32dKBeQ5iCLR5lsA4zM+YgX1HqQ
EWTj126vgvHaDkyz6vWAoL/Sx+cirHFfXWIRDX5Q2hgYlQH+6qXdMgbrxeSYpHnQ
/tHBGFpkFELSAnrGsVMyOwvYBO4LzyeLK9i+ufcWJFoj1FVmsMLHDG8tAoGARdbi
iQQCoYG4DMarO2aQ6cmhN6EN1h0qY7EyBqlwaIZ0okiNfdMcMOjPc41DKCWcRmlO
qlihXcxN9TQFPzO3rH1urAOdBjUPs1qWYhZyrDQyuLyVBBJApyxAtajloDjrob+f
mQIvVDHk7ACN6xG+E7K6+9salnTKbJapD618uQMCgYBNy6XUvzLkP/A1U/UZdtcx
l8GwU/dturLxz4CyGbqDw4ubaYY2e13lnqHUqQgPtiSyH51nq3tdo8G0YAJdfkSv
KvnfslW91fyEBUKnkdW1o3/1UFU/wprZ7ixVL/F42A4xDu7OFE8EnweJOZ0jWceE
OdhCkaIGBCfRnlECRK8UyQ==
-----END PRIVATE KEY-----`
const officialTestMchid = "1900007291"

func TestSignOfficialVectors(t *testing.T) {
	body := `{"appid":"wxd678efh567hg6787","mchid":"` + officialTestMchid + `","description":"Image形象店-深圳腾大-QQ公仔","out_trade_no":"1217752501201407033233368018","notify_url":"https://www.weixin.qq.com/wxpay/pay.php","amount":{"total":100,"currency":"CNY"},"payer":{"openid":"oUpF8uMuAJO_M2pxb1Q9zNjWeS6o"}}`
	msg := BuildSignMessage("POST", "/v3/pay/transactions/jsapi", "1554208460", "593BEC0C930BF1AFEB40B4A08C8FB242", body)
	sig, err := SignMessage(msg, officialTestKey)
	if err != nil {
		t.Fatal(err)
	}
	want1 := "jnks4dlrPw3ZX+ozVvSK39oa0t7OMBsg83BHAwd8BRdUFiVaQNTLTvci+wURgP1OQBbKYhFGvt7iqYpDSTQkp7Uq1sltaQKyncCyrA1g88m5bsKERQfPyT0ahSwKTYJ1CAn9QiJuSJRq1QsQs07eehbU/k9BCS51jTyc1Jpsi2H77HF9f/BnjXAOP3/sPObg6V5Ee4EzwLox684hhuMuIwHo7D8KFk3LIHOKDcNI4It1aCXydFWNpNK+SG86VUDe5kwoDpw4Ulqfu9z8OFDGbDs9TCxEv8iqQzbpxOlEVoOe2kalSYM5kApQb3nZcxdUtoE0liJGW3RGUNE0t4v01A=="
	if sig != want1 {
		t.Fatalf("向量1 不符")
	}
	msg2 := BuildSignMessage("GET", "/v3/refund/domestic/refunds/123123123123", "1554208460", "593BEC0C930BF1AFEB40B4A08C8FB242", "")
	sig2, err := SignMessage(msg2, officialTestKey)
	if err != nil {
		t.Fatal(err)
	}
	want2 := "Lc9VXxmeonkdV8Xk9tmigQFLhl0vRWTerdmoRu01aAnYwIrD/5nsSwE1WlmZGLRlAFTNQ3QsMa0+VRDlJp1Wp5p0nO8EK68b5sJBbjouxaFciIfq1zfDWWz+jqhcMoKXI1A6dPm1AW7D4d30WsMTNzp6g23OXakIsh9LO3lUmwvTuE0BY8ncf6tNGk4wKmvXwERd/ZpoQY3MAVKz+Nakwc+2XBmzT66KcUehU5kr4IvGa/lEU5RZb/q00zP9VLdBhC/jQSX3X1UcJLCtEc4gTmib4tnmAT+bHF/e17ZAuxDNcx6rqT8gNEXqaJGG+1OflMSTU2tpyG65G4dMKdFcoA=="
	if sig2 != want2 {
		t.Fatalf("向量2 不符")
	}
	if BuildSignMessage("GET", "/v3/certificates", "1", "N", "") != "GET\n/v3/certificates\n1\nN\n\n" {
		t.Fatal("空 body 待签串")
	}
}

type qrGolden struct {
	text          string
	version, mask int
	b64           string
}

var qrGoldens = []qrGolden{
	{text: "weixin://wxpay/bizpayurl/up?pr=NwY5Mz9&groupid=00", version: 4, mask: 0, b64: "/kkVP8FqrtBujCIrt0yoZdupgHLsEgMpB/qqqv4A6d4Aqg9WiVRlVngMtxA56T0SrxKskGYZx0qXv68xkX8jCq958rxMNbbeJHtk16o58bGu5T0hCvdSRe31hrgmeR6BgZlwn311+oBARke/lZLq8E7wkQut4e+V0AiU1utRL3sEiu+C/p5FhYA="},
	{text: "weixin://wxpay/bizpayurl?pr=abcdefg", version: 3, mask: 0, b64: "/koT/BXg0G6MSLt0uHXbrM8uwSn9B/qqr+AOGgCqCPCX4uVzVcywrpP94gdsLPA27XU8OXCj/iY6MHbwwxqPp3HuoLtGyL+Em7ov/YBJVHf58GpwSQ0ZusjPjdKmBe6gqHMEaPmv7s2RgA=="},
	{text: "weixin://wxpay/bizpayurl/up?pr=Zx8Kq2M&groupid=00", version: 4, mask: 0, b64: "/kkVP8FKrtBulCIrt0yoZduoAHLsEkMpB/qqqv4Ayd4Aqh9WiRRFVnhMrxA5oTkSryvkEGYAzwqXv+sxkW8CGq9R8qxMM/L8JHtFxio5+D3u5TytKvbBQS31NrpmeRahoZlgvn11/IBgRkc/lJLq8E6wkQutwe+V0ViU5usxL3sEiu+K/o5FhYA="},
	{text: "a", version: 1, mask: 5, b64: "/lv8FZButLt1ZdukrsEZB/qv4BgAgrZ0wO5LmsCrPq09/4BkF/nT0ERHunTl0voul3cEfo/qkwA="},
	{text: "烽火台中文测试", version: 2, mask: 0, b64: "/la/wVxQbo0Lt0V126v67BHhB/qq/gBBAKpuiRysdU3xW5cjWla5qQkF+cru5lCpHZ268vuAaEb/gSvQQjHLqp+d0e+y624TBN9G/tN5gA=="},
	{text: "xxxxxxxxxxxxxx", version: 1, mask: 0, b64: "/jv8FxBujrt05duorsE5B/qv4AYAqkCSZndQ3u86oiuuRABXd/ju8EYjuuRV0neurusEIi/uRYA="},
	{text: "xxxxxxxxxxxxxxx", version: 2, mask: 0, b64: "/lS/wV3Qbo2rt0Xl26si7BFhB/qq/gDNAKpbiRqxk0fdIuqnKyBnl0IA5Tapai6Q3rK+c/wASUd/iWrwQhEbqo/V0Oh662lrBB3i/rOlgA=="},
	{text: strings.Repeat("x", 26), version: 2, mask: 0, b64: "/hU/wWqQboqrt09V26rS7BDpB/qq/gBaAKolCVzpU1WMovaoqy/510DDlTYYKi6bKrKT1fwAdUd/iurwTpE7q0/F0lhy6qlrBCni/tWlgA=="},
	{text: strings.Repeat("x", 27), version: 3, mask: 0, b64: "/gJT/BVikG6KSrt0uVXbrs0uwTHpB/qqr+AOKgCqSNCXgy1TWcjqLsKNqyn0NXQI8ZU3eRCi+Tsqshaw10PprVNu2Oou4G2rKvwz/ABlhHf5kWrwTyERutiPxdPOhy61aWsEWd4v6dOlgA=="},
	{text: strings.Repeat("x", 42), version: 3, mask: 0, b64: "/m1T/BeqkG6aqrt0xVXbqlUuwRKpB/qqr+AAqgCqVVCQZtVTdcSqLmtaqyG1VXRaZVU32Sqi/JGqsjN1V0NNFVNv6Kou4tqrKLRV/ABhVHf4qurwR6kTuoNPxdOFh+6hqWsEap4v7DWlgA=="},
	{text: strings.Repeat("x", 43), version: 4, mask: 2, b64: "/mqfP8EYklBuusGrt1oGtdut/KLsFMGtB/qqqv4BwXoAvibbPgC/bbDuwdCswRysE8T3KfzIiKsHDxzOssw7gkk8I1XLTOKlT7Dfisks2agg08GzI1TOg95bDv+Y0s05SXk/ui7b/IBKbcT/ldDq0F0sMcuuCe/N1JsGRuo+sYkEgkps/sPLnQA="},
	{text: strings.Repeat("x", 62), version: 4, mask: 0, b64: "/n1VP8FyqpBuhKqrt0dVVduq1VLsEKqpB/qqqv4A2qoAqnVVCSbJVVN87Kqi6j+qqyMitVdFpcVVNErSqi/gjqqy9sNVdCquVVNGw6qi8LOqqyamdVdCjWVVNpkqqi6DQqqzs/FV/QBsVUd/larq8ElqkSurVU/F0yVYdutiqWsEsqni/rFVpYA="},
	{text: strings.Repeat("x", 63), version: 5, mask: 2, b64: "/i9q6/wTlaCQbr3vJLt1NbTV260Jtq7BX9FJB/qqqq/gGKASAL4wP+viTN4Da7S0i2QXm81KJRj8zLb6fndvtrgZRRJBarbs0lHbOJVvoQTrV2uf1O0EFvHSeSUa5r2m+lZATba52PyKQXosIBJRnqY/76RsTgNrquYLZBcAZUolKWXstvsAc2+0e/n9EitwXqzREbrilf+l1ktXv66/7SdTBJp5EB/r/bYrgA=="},
	{text: strings.Repeat("x", 84), version: 5, mask: 0, b64: "/lFVU/wUnqqQboSqqrt0nlVV263FVS7BHCqpB/qqqq/gCrqqAKpP1VCUTblVU3PhKqovmkKqqyzxNVV0GjhVVTauwqqi958qqrJriVVXRsIFVVN20aqqLuCmqqsn5/VVdF6+VVU02pKqov8F6qqy1ltVV0ApFVVTYMWqqi6LhqqrK6aVVf2AWVVUd/iyqurwTCqpErq9VU/F0XVVhy64qqlvBJaqni/t1VWlgA=="},
	{text: strings.Repeat("x", 85), version: 6, mask: 0, b64: "/lpRUT/BXdqakG6FWjort0GNnZXbr6dXUuwQ/qqpB/qqqqr+AJGqqgCqfdVVCVgOFVVTU/lKqqL1mfqqqynw1V1bQaFhnZ40P9KOji5JjKmpskeExUV0Ul61dVN/x+srIv+Iji4rIGRLExdGqOlFRTd+dqqqL/gEqqqwB0zVVXX6MBVVU2bKaqqy7yTaqq8sYe3V1UPj1dnaNnyC6Ogu+m+amrKan1RU/ABXF1dHf5pSsurwT5Li0SuqsTEvxdJCVFhy6iSqqW8Efeqp4v7HdVWlgA=="},
	{text: strings.Repeat("x", 106), version: 6, mask: 3, b64: "/r3bbb/BXmSSUG6fxJJLt1ILbbXbpkttsuwRcJJJB/qqqqr+AZeSSQC3dW22pfqELbbdQvcySSzGFOJJJRa+fbbZei9ZttsMia5JJBdDpkkkilc8NttMzmZ222u9j4kkmhO4aSSTzmaO22+gBQrbbdWLFSSSzcNjJJJQH8/bbZeCxhttsO2tpJJBZ4VkkkioIvNttMkgn222uo9qkkmgEfGSSTx7gG22+gBZLbbFf6zySWrQVeJJERuiy7bP/dV4ttZG6gxJJ1cEhckn2v7RttudAA=="},
	{text: strings.Repeat("x", 107), version: 7, mask: 2, b64: "/gpXVkv8Eiwv5pBuuio6dLt1ivRGNdup3f9jrsF0FE5BB/qqqqqv4BwNFTwAvg0vg1PgAX92sOjQ1gFfK+3AoHBDxc2lxrE1BIwLbqEOjw0wZ8q+xCbGlTxcJlzgA1BJiZ56sOjx8ud/K+1JaWETxcP8Hvw1/PxY5EsMTWsxK3Lqyx7TFT0c/8nfg0/JhG3SsEDWjxnfLUyzPUtr7/1uC4iUrJBewS4ED6yNv6rUzRmklT787uOpg0rNp9LWsEDCyJjfLUzxkk/T78m+Y/o0/IB8rHsET/js6nKq0FUTFT0cutIvg1/N18sWsJRustMfLg0E4b5H2s/oo1l0fQA="},
	{text: strings.Repeat("x", 122), version: 7, mask: 0, b64: "/mjZbov8FsOh3pBug6mkRLt0nheINduvJf7vrsEiPF3BB/qqqqqv4AiLHd8Aqlbvu7CWKR30iAte+OTxEw5CqILd/S7p7sO7PGSFn0iAte6yTxEw/QWoLd/STjjsO7PCyV30iAtj60TxEw/DWYLd/Sj7pvu7/HxS3EiEdat+KxFq8xFZHd8Sz7o/u6/HpM5ciKNYzepRFa85JSjd1z7gO2u6lHLApciKNs8LpRFa57o6jd1yggA2u6lDjx1ciKNC8XpRFa7zoqjd1ympm/u6/AB7lEiMd/mjaxEq8E6VHd8SupHvu7/F0CqIiHdusCERFu8EWd3d4i/sm7u6RYA="},
	{text: strings.Repeat("x", 123), version: 8, mask: 0, b64: "/jY2xEC/wUNx5mfQbojAJERrt0WSmIgl26pfPu7C7BHi0d3RB/qqqqqq/gAgFF3fAKpXt/u6iR56c8iIS1G8YtEREOcz+x3d3SywRdu7s8OBY6iIgLbqpfkREw7gPKnIi9IeSreu7zwiFdOCIgtW+bqTu7DgvusZ3f0ua5Vfu7PHiS06iIC3P72vkRPuERF8Xd8SOrqyu7qsFFohGIhHX+c7+RE+4KrPcd3nJC9GubupQ8rwaoiKNr1bl5EVrzrWFmZlcWahlREQlDzgsC3do0OakjzM2uwFrzXd1yF1iTG7qULjTiKIijUdKDORFa7hQDdd3XLjgPP7uvwAS9MYiMd/i0KpESrwQRvF3fErqN3/u7/F0tuViId263BmERbvBN4qSIoi/vrWLu5FgA=="},
	{text: strings.Repeat("x", 152), version: 8, mask: 2, b64: "/lDg1gi/wQkJPlHQbrYFynxrt1YcsGul26x+f2DC7BUNEeUxB/qqqqqq/gEY1FPnAL40O+NYviB0S2sGM5K9AR8p038YdSU+cx86e7g1iyUoobawYzq5o5HynTdKSJJT5zEmwxuDWLJAoAtrBjOYw3kfKdNgL0UlPnMR5aW4NYslqcq2sGM5/jef8p/3ETicU+cROtk+o1mqRFQZGwZHk/dY/ym/fC0FTT5ZFTNd0jWRpQEArLBpuuvNi3KbluEiVNPlkVJ2nSNZGlxUWssGm5yicLcpuXSlMU0+WRb6KdI1kaDLJaywabke5Atym5bjWdTT5ZHj43/jWfoAResbBse/k6mvKetwXpnFPnEbquG+NY+l1AuZsGT+6u4ecpjRBGrZk+bB/tlYY1nLgA=="},
	{text: strings.Repeat("x", 153), version: 9, mask: 0, b64: "/lvutuwj/BefMB3nkG6BwKpGRLt0wOE4qNXbrR1f7+ouwTP7xdnxB/qqqqqqr+AMCrHt3wCqAa77O7CQQbRfTIgLTdhST1ETDnJhaCnd/S4mmWx7uzwEx2n2iIC0Hf0k+REw6pnUgtXf0mdoBsObs8PGRl9JiAtbztVPCRMOqdu8Ldj9IDURTDvrPERywviKALYZ2iLRGzD9tFuT3tfS39bu+7OfxEdq1EjJR36/KGsVDq9RVgkc3fEt/O7/q7r8Zn4NVAiKN89zA1MRWvUoXKxd3XDKJqdJu6lHB2BW2IijcuwwJJEVryIp+o2d1yKgA3a/upRgZs1cqIo1rlPKUZFa8Cb7KN1tcl/Z22u5KUSB5kXInKN3qL4lENWuwZPqjc2XIS/If7q+/ABsoUSArHf47xKxMarwSCnx7d8SuuFE+zu/xdIWIIyIdy6myTFRFukEklHJ3eIv7xV6+7pFgA=="},
	{text: strings.Repeat("x", 180), version: 9, mask: 0, b64: "/l7tlu6j/Be2Oh3fkG6AcJpERLt0yGF4iFXbrP1f7u4uwTf7xd3RB/qqqqqqr+AMCrHd3wCqAY77u7CQQbZfSIgLTdhSTxETDnFhaC3d/S0mmOw7uzwUh2X0iIC0Hv0k8REw7qnXgt3f0laIHsO7s8NIQt9IiAtztlRPERMPiZ+4Ld39JLPZbDu7PCJRwfSIgLQ5zSTxETD8tQeC3d/SX8zO+7u/xEeb3EiIR367ICsRFq9RVskd3fEt/Oz/u7r8ZH4dXIiKN+9zAlERWvUoXKjd3XLKJr9ru6lfB2AVyIijeuw0JREVrwIp2o3d1yG2E3a7upRg9oVciIo07V2iURFa6iILqN3dch+CX2u7qUKF4lXIiKN3rp4lERWuwIXqjd3XIS5of7u6/ABqgUSIjHf4roaxESrwSy2R3d8SuuFi+7u/xdIXKIiId26myRERFukEklnd3eIv7xX7u7pFgA=="},
	{text: strings.Repeat("x", 181), version: 10, mask: 2, b64: "/mGz1ghnP8EZq35SppBuqHUKHKfLt1ZrIHsGJduvGrvo1hLsFWpXHT5RB/qqqqqqqv4Bc1zHpSwAvjEbfxglPlR7FtsmuOj+zbMnIfC+0KYFCj1bxcuzGd61AVBM57VE8CoOj9xXPzLeq+16JlET5Txei1UXQ1g1BUJ6G9sGsOj01TYnKfK+0DZliX7jxcj01VZ1q1BMCSLdkH8OjHkywnqDK+0CZriS5TxcD2U1Ylg1BIDiEduGsuj39KwvifM+yRahhHZQ0cOuw1K3g8rMRl0fEWtMTr9Y2/sfb+w4QxT79X78Y+y0iUh0rLamUIEOkEDghOwdq/rUpZjBL75T78Y4mvYVg0rC6nXukGsEDvnO6pqfLUwpDACr4D78b6HVCV00rKqXYsEEMEDsmPK9qVLU2xrCD45Tb8IundDdg2rKzrZsBGsUDpuOa9afNU3wrCD3pS78A2C9Pxgk/IBr9tEmuET/mkYqofCq0FrixH1b0cuuK7/1AV/N1pNHQCoJQuo8forergkEYykv5T2s/oY1XVg0fQA="},
	{text: strings.Repeat("x", 213), version: 10, mask: 0, b64: "/npd7u7rP8FTo53d3pBulJCERETLt0TpGIiIJdupolvu7tLsEWn5Hd3RB/qqqqqqqv4AS7tF3d8AqlIXf7u7CQ727TiIiAt09JApEREw7oWrsd3d/Sq9cTW7u7PDj2LjiIiAt0/dApEREw6Y3rcd3d/Qs5aNW7u7PaDUJDiIiAt6/dupEREw6Jnksd3d/Stz7rW7u7PCLIKTiIiAtJ79upEREw+KXrsd3d/SN5bbW7u7PCKoGTiIiAtr78+vkRE+6RavvF3d8S+oi7K7u6rExo6RGIiEdv7Q6/kRF+/xdft13d1yawi5Mbu6lFwrqyKIiKMmrC4zkRFa2TtvN13d1yXyo1Mbu6lMwpZyKIiKNgrBszkRFa+j9CN13d1yW2ojMbu6lEwhSiKIiKNTphMzkRFa6zpKN13d1ymxIzMbu6lC4pTiKIiKNpwAUzkRFa/zvMN13d1yA4CzP7u6/ABmTjGIiMd/gqUqkREq8EkcvF3d8Suoexf7u7/F0kTxeIiHeus2UmkRFusEW8eh3d4i/sWvZbu6RYA="},
}

func unpackQr(t *testing.T, b64 string, size int) [][]bool {
	raw, err := base64.StdEncoding.DecodeString(b64)
	if err != nil {
		t.Fatal(err)
	}
	out := make([][]bool, size)
	for r := 0; r < size; r++ {
		row := make([]bool, size)
		for c := 0; c < size; c++ {
			i := r*size + c
			row[c] = raw[i>>3]&(0x80>>uint(i&7)) != 0
		}
		out[r] = row
	}
	return out
}

func TestQrGoldenVectors(t *testing.T) {
	for _, g := range qrGoldens {
		d, err := EncodeQrDetail(g.text)
		if err != nil {
			t.Fatal(err)
		}
		label := g.text
		if len(label) > 12 {
			label = label[:12]
		}
		if d.Version != g.version || d.Mask != g.mask {
			t.Fatalf("%q version/mask = %d/%d want %d/%d", label, d.Version, d.Mask, g.version, g.mask)
		}
		want := unpackQr(t, g.b64, g.version*4+17)
		for r := range want {
			for c := range want[r] {
				if d.Matrix[r][c] != want[r][c] {
					t.Fatalf("%q 矩阵 (%d,%d) 不符", label, r, c)
				}
			}
		}
	}
	svg, err := RenderQrSvg("weixin://wxpay/bizpayurl?pr=MOCKABC", 240, "")
	if err != nil || !strings.Contains(svg, "<svg") {
		t.Fatalf("svg: %v", err)
	}
}
