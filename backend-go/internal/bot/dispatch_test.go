package bot

import "testing"

func TestChatRefRoundTrip(t *testing.T) {
	ref := ChatRefOf("feishu", "int1", "oc:a:b")
	p, i, c, ok := ParseChatRef(ref)
	if !ok || p != "feishu" || i != "int1" || c != "oc:a:b" {
		t.Fatalf("往返: %q -> %s %s %s %v", ref, p, i, c, ok)
	}
	if _, _, _, ok := ParseChatRef("nocolon"); ok {
		t.Fatal("坏 ref 应解析失败")
	}
}

func TestResolveDispatchGates(t *testing.T) {
	if _, deny := ResolveDispatch("", nil); deny == "" {
		t.Fatal("无 sender 应拒")
	}
	if _, deny := ResolveDispatch("u1", nil); deny == "" {
		t.Fatal("未绑定应拒")
	}
	viewer := &DispatchMember{MemberID: "m1", Role: "viewer", TenantMatch: true, Active: true}
	if _, deny := ResolveDispatch("u1", viewer); deny == "" {
		t.Fatal("无创作权限应拒")
	}
	editor := &DispatchMember{MemberID: "m1", Role: "editor", TenantMatch: true, Active: true}
	id, deny := ResolveDispatch("u1", editor)
	if deny != "" || id != "m1" {
		t.Fatalf("editor 应放行: %s %q", id, deny)
	}
	if StatusLabel("done") == "done" || !IsLiveStatus("running") || IsLiveStatus("done") {
		t.Fatal("状态话术/活性判定不对")
	}
}
