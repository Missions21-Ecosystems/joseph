package config

import "testing"

func TestControlOnlyWhenPrivate(t *testing.T) {
	t.Setenv("JOSEPH_PASSWORD", "12345678")
	t.Setenv("JOSEPH_HOOK_TOKEN", "0123456789abcdef01234567")
	for _, c := range []struct {
		bind, addr string
		want       bool
	}{
		{"", "", true}, {"127.0.0.1", ":10031", true}, {"127.0.0.1", "", true}, {"", "127.0.0.1:9000", true}, {"", "[::1]:9000", true},
		{"", ":10031", false}, {"", "0.0.0.0:10031", false}, {"0.0.0.0", ":10031", false}, {"0.0.0.0", "", false}, {"192.168.1.5", "", false},
	} {
		t.Setenv("JOSEPH_BIND", c.bind)
		t.Setenv("JOSEPH_ADDR", c.addr)
		got, err := Load()
		if err != nil || got.Control != c.want {
			t.Errorf("bind %q addr %q: control %v, %v", c.bind, c.addr, got.Control, err)
		}
	}
}
