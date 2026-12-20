package egress

import "testing"

func TestBlockKeyIPv4(t *testing.T) {
	if got := BlockKey("203.0.113.7"); got != "203.0.113.7/32" {
		t.Errorf("BlockKey IPv4 = %q", got)
	}
}

func TestBlockKeyIPv6(t *testing.T) {
	cases := map[string]string{
		"2606:4700:110:853b:20da:8828:4e2d:4d3b": "2606:4700:110:853b::/64",
		"2606:4700:110:853b::1":                  "2606:4700:110:853b::/64",
	}
	for ip, want := range cases {
		if got := BlockKey(ip); got != want {
			t.Errorf("BlockKey(%q) = %q, want %q", ip, got, want)
		}
	}
}

func TestExpandIPv6(t *testing.T) {
	if got := expandIPv6("2606:4700::1"); len(got) != 8 {
		t.Errorf("expandIPv6 corto = %v", got)
	}
	if expandIPv6(":::") != nil {
		t.Error("IPv6 inválida debería dar nil")
	}
}

func TestValidateProxyURL(t *testing.T) {
	for _, ok := range []string{"socks5://127.0.0.1:9050", "socks5h://host:1080", "http://p:80", "https://p:443"} {
		if err := ValidateProxyURL(ok); err != nil {
			t.Errorf("ValidateProxyURL(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"ftp://x:1", "socks5://sinpuerto", "http://sinpuerto"} {
		if err := ValidateProxyURL(bad); err == nil {
			t.Errorf("ValidateProxyURL(%q) debería fallar", bad)
		}
	}
}

func TestProbeDirecto(t *testing.T) {
	if testing.Short() {
		t.Skip("red en -short")
	}
	r := Probe("", 8e9)
	if r.IP == "" {
		t.Skip("sin red en el sandbox; probe directo no devuelve IP")
	}
	if r.Err != "" {
		t.Errorf("probe directo: %s", r.Err)
	}
}
