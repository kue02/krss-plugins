package tailscale

import "testing"

func TestNormalizeConfig(t *testing.T) {
	c := NormalizeConfig("", "", "")
	if c.Mode != ModeTailnet || c.Hostname != defaultHostname || c.AuthKey != "" {
		t.Fatalf("默认值错误: %+v", c)
	}

	c = NormalizeConfig(" funnel ", "  key ", "  myhost ")
	if c.Mode != ModeFunnel || c.Hostname != "myhost" || c.AuthKey != "key" {
		t.Fatalf("归一化错误: %+v", c)
	}

	// 掩码视为未填写。
	c = NormalizeConfig(ModeTailnet, MaskedValue, "")
	if c.AuthKey != "" {
		t.Fatalf("掩码应被清空: %+v", c)
	}

	// 未知模式回落 tailnet。
	c = NormalizeConfig("bogus", "", "")
	if c.Mode != ModeTailnet {
		t.Fatalf("未知模式应回落 tailnet: %+v", c)
	}
}

func TestConfigFingerprint(t *testing.T) {
	a := NormalizeConfig(ModeTailnet, "k1", "host")
	b := NormalizeConfig(ModeFunnel, "k1", "host")
	if a.Fingerprint() == b.Fingerprint() {
		t.Fatal("模式变化指纹必须不同")
	}
	c := NormalizeConfig(ModeTailnet, "k2", "host")
	if a.Fingerprint() == c.Fingerprint() {
		t.Fatal("AuthKey 变化指纹必须不同")
	}
	d := NormalizeConfig(ModeTailnet, "k1", "host2")
	if a.Fingerprint() == d.Fingerprint() {
		t.Fatal("Hostname 变化指纹必须不同")
	}
}
