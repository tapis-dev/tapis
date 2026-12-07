package netguard

import (
	"net/netip"
	"testing"
)

func TestIsLoopbackURL(t *testing.T) {
	cases := []struct {
		url  string
		want bool
	}{
		{"http://localhost:11434/v1", true},
		{"http://127.0.0.1:8080/hook", true},
		{"https://[::1]:8443/hook", true},
		{"file:///etc/passwd", false},
		{"http://169.254.169.254/latest/meta-data/", false},
		{"https://api.openai.com/v1", false},
		{"", false},
	}
	for _, tc := range cases {
		if got := IsLoopbackURL(tc.url); got != tc.want {
			t.Errorf("IsLoopbackURL(%q) = %v, want %v", tc.url, got, tc.want)
		}
	}
}

func TestIPGuards(t *testing.T) {
	imds := netip.MustParseAddr("169.254.169.254")
	if !isLinkLocalOrMetadata(imds) {
		t.Fatal("expected IMDS 169.254.169.254 to be blocked")
	}
	loopback := netip.MustParseAddr("127.0.0.1")
	if isLinkLocalOrMetadata(loopback) {
		t.Fatal("loopback must stay allowed for self-hosted/local webhooks")
	}
	if !isPrivateOrLocal(loopback) {
		t.Fatal("loopback must be blocked in publicOnly mode")
	}
	lan := netip.MustParseAddr("10.0.1.25")
	if isLinkLocalOrMetadata(lan) {
		t.Fatal("private LAN must stay allowed for self-hosted internal ERPs")
	}
	if !isPrivateOrLocal(lan) {
		t.Fatal("private LAN must be blocked in publicOnly mode")
	}
	publicIP := netip.MustParseAddr("8.8.8.8")
	if isLinkLocalOrMetadata(publicIP) || isPrivateOrLocal(publicIP) {
		t.Fatal("public IP must be allowed")
	}
}

func TestHostMatchesSuffix(t *testing.T) {
	if !HostMatchesSuffix("lookaside.fbsbx.com", "fbsbx.com", "whatsapp.net") {
		t.Fatal("expected subdomain match")
	}
	if HostMatchesSuffix("evil-fbsbx.com", "fbsbx.com") {
		t.Fatal("must not match lookalike domain")
	}
}
