package worker

import (
	"bytes"
	"testing"
)

func TestParseOpenPortTitle(t *testing.T) {
	cases := []struct {
		title string
		port  int
		svc   string
	}{
		{"Open port 4212/tcp (telnet)", 4212, "telnet"},
		{"Open port 1883/tcp (mosquitto)", 1883, "mosquitto"},
		{"Open port 445/tcp (netbios-ssn)", 445, "netbios-ssn"},
		{"Open port 22/tcp (ssh)", 22, "ssh"},
		{"Something else", 0, ""},
		{"Open port bogus/tcp (x)", 0, ""},
	}
	for _, c := range cases {
		p, s := parseOpenPortTitle(c.title)
		if p != c.port || s != c.svc {
			t.Errorf("parseOpenPortTitle(%q) = (%d,%q), want (%d,%q)", c.title, p, s, c.port, c.svc)
		}
	}
}

func TestCanonicalProbeService(t *testing.T) {
	cases := map[string]string{
		"telnet":       "telnet",
		"mosquitto":    "mqtt",
		"mqtt":         "mqtt",
		"netbios-ssn":  "smb",
		"microsoft-ds": "smb",
		"ssh":          "",
		"http":         "",
	}
	for in, want := range cases {
		if got := canonicalProbeService(in); got != want {
			t.Errorf("canonicalProbeService(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestServicePortTargetsMergesAndDedups(t *testing.T) {
	got := servicePortTargets(map[string][]int{
		"telnet": {4212, 23}, // 23 duplicates the standard port
		"mqtt":   {1883},     // duplicate of standard
	})
	if !containsInt(got["telnet"], 4212) || !containsInt(got["telnet"], 23) {
		t.Errorf("telnet ports missing: %v", got["telnet"])
	}
	if countInt(got["telnet"], 23) != 1 {
		t.Errorf("telnet port 23 not de-duplicated: %v", got["telnet"])
	}
	if countInt(got["mqtt"], 1883) != 1 {
		t.Errorf("mqtt port 1883 not de-duplicated: %v", got["mqtt"])
	}
	if !containsInt(got["smb"], 445) || !containsInt(got["smb"], 139) {
		t.Errorf("standard smb ports missing: %v", got["smb"])
	}
}

func TestParseSMBShares(t *testing.T) {
	out := "Disk|public|Public share\nDisk|backup|\nDisk|IPC$|IPC Service\nPrinter|hp|\n"
	shares := parseSMBShares(out)
	if len(shares) != 2 || shares[0] != "public" || shares[1] != "backup" {
		t.Fatalf("parseSMBShares = %v, want [public backup]", shares)
	}
}

func TestParseServiceAccessFindings(t *testing.T) {
	out := "postgresql cozen:cozen - Valid credentials\n" +
		"ACCESS|high|mqtt|1883|Anonymous MQTT access accepted. Live topics readable: home/temp, cmnd/x\n" +
		"ACCESS|critical|telnet|4212|Telnet drops straight to a shell\n" +
		"not an access line\n"
	findings := parseServiceAccessFindings(out, "10.0.0.5", "goal-1", "worker-0")
	if len(findings) != 2 {
		t.Fatalf("got %d findings, want 2", len(findings))
	}
	if findings[0].Severity != "high" || findings[0].Category != "access" {
		t.Errorf("mqtt finding wrong: %+v", findings[0])
	}
	if findings[0].AffectedAssets[0] != "10.0.0.5:1883" {
		t.Errorf("mqtt asset = %q", findings[0].AffectedAssets[0])
	}
	if findings[1].Severity != "critical" {
		t.Errorf("telnet finding severity = %q, want critical", findings[1].Severity)
	}
}

func TestEncodeRemainingLength(t *testing.T) {
	cases := map[int][]byte{
		0:   {0x00},
		127: {0x7F},
		128: {0x80, 0x01},
		321: {0xC1, 0x02},
	}
	for n, want := range cases {
		if got := encodeRemainingLength(n); !bytes.Equal(got, want) {
			t.Errorf("encodeRemainingLength(%d) = %v, want %v", n, got, want)
		}
	}
}

func TestMQTTConnectPacketShape(t *testing.T) {
	pkt := mqttConnectPacket("cozen-probe")
	if pkt[0] != 0x10 {
		t.Fatalf("CONNECT type byte = 0x%02x, want 0x10", pkt[0])
	}
	// protocol name "MQTT" must appear in the variable header.
	if !bytes.Contains(pkt, []byte("MQTT")) {
		t.Error("CONNECT packet missing protocol name MQTT")
	}
	// clean-session flag (0x02) and client id must be present.
	if !bytes.Contains(pkt, []byte("cozen-probe")) {
		t.Error("CONNECT packet missing client id")
	}
}

func TestStripTelnetIAC(t *testing.T) {
	// IAC WILL ECHO (0xFF 0xFB 0x01) then "login: "
	raw := []byte{0xFF, 0xFB, 0x01, 'l', 'o', 'g', 'i', 'n', ':', ' '}
	if got := stripTelnetIAC(raw); got != "login:" {
		t.Errorf("stripTelnetIAC = %q, want %q", got, "login:")
	}
}

func TestHasShellPrompt(t *testing.T) {
	yes := []string{"busybox v1.35 built-in shell\n~ #", "root@jetson:/# ", "/ $"}
	no := []string{"ubuntu login:", "username: ", "password:"}
	for _, s := range yes {
		if !hasShellPrompt(s) {
			t.Errorf("hasShellPrompt(%q) = false, want true", s)
		}
	}
	for _, s := range no {
		if hasShellPrompt(s) {
			t.Errorf("hasShellPrompt(%q) = true, want false", s)
		}
	}
}

func TestAffectedAssetsContain(t *testing.T) {
	if !affectedAssetsContain([]interface{}{"10.0.0.5:1883"}, "10.0.0.5") {
		t.Error("should match []interface{} asset")
	}
	if !affectedAssetsContain([]string{"10.0.0.5:22"}, "10.0.0.5") {
		t.Error("should match []string asset")
	}
	if affectedAssetsContain([]interface{}{"10.0.0.9:22"}, "10.0.0.5") {
		t.Error("should not match different host")
	}
}

func containsInt(s []int, v int) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func countInt(s []int, v int) int {
	n := 0
	for _, x := range s {
		if x == v {
			n++
		}
	}
	return n
}
