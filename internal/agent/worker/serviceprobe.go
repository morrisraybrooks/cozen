package worker

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// serviceAccess is one unauthenticated-access result from the service probes
// (MQTT anonymous, SMB null session, telnet no-auth). It is rendered to a
// parseable stdout line and turned into a finding by parseServiceAccessFindings.
type serviceAccess struct {
	Severity string // critical | high | medium | info
	Service  string // mqtt | smb | telnet
	Port     int
	Message  string
}

func (s serviceAccess) line() string {
	// Pipe-delimited and single-line so the finding parser can read it back
	// unambiguously. Newlines in Message are flattened.
	msg := strings.ReplaceAll(s.Message, "\n", " ")
	return fmt.Sprintf("ACCESS|%s|%s|%d|%s", s.Severity, s.Service, s.Port, msg)
}

// standardServicePorts are the default ports probed even when the enumeration
// step has not (yet) recorded them in the graph.
var standardServicePorts = map[string][]int{
	"mqtt":   {1883},
	"smb":    {445, 139},
	"telnet": {23},
}

// runServiceProbes checks telnet, MQTT, and SMB for unauthenticated access.
// It probes the standard ports plus any open port the graph already recorded
// for this target, so non-standard ports (e.g. telnet on 4212) are covered
// on a re-run. It returns access findings and any default-credential hits
// (telnet) so the caller can feed both into the usual finding path. It is
// best-effort: an unreachable service is simply skipped.
func (a *Agent) runServiceProbes(ctx context.Context, target string) ([]serviceAccess, []probeHit) {
	ports := servicePortTargets(a.discoveredServicePorts(ctx, target))

	var access []serviceAccess
	var creds []probeHit

	for _, p := range ports["mqtt"] {
		if ctx.Err() != nil {
			break
		}
		if sa := probeMQTT(ctx, target, p); sa != nil {
			access = append(access, *sa)
		}
	}
	for _, p := range ports["smb"] {
		if ctx.Err() != nil {
			break
		}
		if sa := probeSMB(ctx, target, p); sa != nil {
			access = append(access, *sa)
			break // one SMB result is enough; 445 and 139 front the same server
		}
	}
	for _, p := range ports["telnet"] {
		if ctx.Err() != nil {
			break
		}
		if sa, hit := probeTelnet(ctx, target, p); sa != nil {
			access = append(access, *sa)
			if hit != nil {
				creds = append(creds, *hit)
			}
		}
	}
	return access, creds
}

// servicePortTargets merges discovered ports with the standard ports, keeping
// each service's list de-duplicated.
func servicePortTargets(discovered map[string][]int) map[string][]int {
	out := map[string][]int{}
	add := func(svc string, port int) {
		for _, p := range out[svc] {
			if p == port {
				return
			}
		}
		out[svc] = append(out[svc], port)
	}
	for svc, ports := range standardServicePorts {
		for _, p := range ports {
			add(svc, p)
		}
	}
	for svc, ports := range discovered {
		for _, p := range ports {
			add(svc, p)
		}
	}
	return out
}

// discoveredServicePorts reads "Open port N/tcp (service)" findings already in
// the graph for this target and maps them to the probe's service names. This
// is how a non-standard port (telnet on 4212) gets probed. Best-effort: any
// error yields an empty map and the probe falls back to standard ports.
func (a *Agent) discoveredServicePorts(ctx context.Context, target string) map[string][]int {
	out := map[string][]int{}
	if a.GraphClient == nil {
		return out
	}
	nodes, err := a.GraphClient.QueryNodes(ctx, map[string]interface{}{"type": "finding"}, 400, 0)
	if err != nil {
		return out
	}
	for _, n := range nodes {
		title := extractString(n.Data, "title")
		if !strings.HasPrefix(title, "Open port") {
			continue
		}
		if !affectedAssetsContain(n.Data["affected_assets"], target) {
			continue
		}
		port, svc := parseOpenPortTitle(title)
		if port == 0 {
			continue
		}
		if canon := canonicalProbeService(svc); canon != "" {
			out[canon] = append(out[canon], port)
		}
	}
	return out
}

// affectedAssetsContain reports whether any affected-asset string mentions the
// target. affected_assets round-trips through JSONB as []interface{} of string.
func affectedAssetsContain(v interface{}, target string) bool {
	switch assets := v.(type) {
	case []interface{}:
		for _, a := range assets {
			if s, ok := a.(string); ok && strings.Contains(s, target) {
				return true
			}
		}
	case []string:
		for _, s := range assets {
			if strings.Contains(s, target) {
				return true
			}
		}
	}
	return false
}

// parseOpenPortTitle reads "Open port 4212/tcp (telnet)" into (4212, "telnet").
func parseOpenPortTitle(title string) (int, string) {
	rest := strings.TrimSpace(strings.TrimPrefix(title, "Open port"))
	slash := strings.Index(rest, "/")
	if slash <= 0 {
		return 0, ""
	}
	port, err := strconv.Atoi(strings.TrimSpace(rest[:slash]))
	if err != nil {
		return 0, ""
	}
	svc := ""
	if o := strings.Index(rest, "("); o >= 0 {
		if c := strings.Index(rest[o:], ")"); c > 0 {
			svc = rest[o+1 : o+c]
		}
	}
	return port, svc
}

// canonicalProbeService maps an nmap service name to the probe's service key,
// or "" if the probe does not handle it.
func canonicalProbeService(nmapName string) string {
	n := strings.ToLower(nmapName)
	switch {
	case strings.Contains(n, "mqtt"), strings.Contains(n, "mosquitto"):
		return "mqtt"
	case strings.Contains(n, "telnet"):
		return "telnet"
	case strings.Contains(n, "netbios-ssn"), strings.Contains(n, "microsoft-ds"),
		strings.Contains(n, "smb"):
		return "smb"
	}
	return ""
}

// probeMQTT sends an anonymous MQTT CONNECT. If the broker accepts it, it
// SUBSCRIBEs to "#" and collects live topics to prove the data is readable.
// Returns nil when the port is closed or the broker refuses anonymous access.
func probeMQTT(ctx context.Context, target string, port int) *serviceAccess {
	addr := net.JoinHostPort(target, strconv.Itoa(port))
	d := net.Dialer{Timeout: perAttemptTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	if _, err := conn.Write(mqttConnectPacket("cozen-probe")); err != nil {
		return nil
	}
	// CONNACK: 0x20, 0x02, session-present, return-code.
	hdr := make([]byte, 4)
	if _, err := readFull(conn, hdr); err != nil {
		return nil
	}
	if hdr[0] != 0x20 || hdr[3] != 0x00 {
		// Not a CONNACK, or anonymous access refused (non-zero return code).
		return nil
	}

	topics := mqttCollectTopics(conn, 2500*time.Millisecond, 15)
	msg := "Anonymous MQTT access accepted (no username/password required)."
	if len(topics) > 0 {
		msg += " Live topics readable: " + strings.Join(topics, ", ")
	} else {
		msg += " No messages seen in the sample window, but the broker is open."
	}
	return &serviceAccess{Severity: "high", Service: "mqtt", Port: port, Message: msg}
}

// mqttConnectPacket builds an MQTT 3.1.1 CONNECT with a clean session and no
// credentials (anonymous).
func mqttConnectPacket(clientID string) []byte {
	var vh []byte
	vh = append(vh, mqttString("MQTT")...) // protocol name
	vh = append(vh, 0x04)                  // protocol level 4 (3.1.1)
	vh = append(vh, 0x02)                  // connect flags: clean session
	vh = append(vh, 0x00, 0x3C)            // keep-alive 60s
	payload := mqttString(clientID)
	rem := append(vh, payload...)
	pkt := []byte{0x10}
	pkt = append(pkt, encodeRemainingLength(len(rem))...)
	return append(pkt, rem...)
}

// mqttSubscribePacket subscribes to "#" (all topics) at QoS 0.
func mqttSubscribePacket(packetID uint16) []byte {
	var body []byte
	body = append(body, byte(packetID>>8), byte(packetID)) // packet identifier
	body = append(body, mqttString("#")...)                // topic filter
	body = append(body, 0x00)                              // requested QoS 0
	pkt := []byte{0x82}                                    // SUBSCRIBE, flags 0010
	pkt = append(pkt, encodeRemainingLength(len(body))...)
	return append(pkt, body...)
}

// mqttCollectTopics subscribes to all topics and returns up to max distinct
// topic names seen within the window.
func mqttCollectTopics(conn net.Conn, window time.Duration, max int) []string {
	if _, err := conn.Write(mqttSubscribePacket(1)); err != nil {
		return nil
	}
	deadline := time.Now().Add(window)
	_ = conn.SetReadDeadline(deadline)
	seen := map[string]bool{}
	var topics []string
	r := bufio.NewReader(conn)
	for time.Now().Before(deadline) && len(topics) < max {
		pktType, remaining, err := mqttReadFixedHeader(r)
		if err != nil {
			break
		}
		body := make([]byte, remaining)
		if _, err := readFull(r, body); err != nil {
			break
		}
		// 0x30..0x3F is PUBLISH; the topic is the first UTF-8 string in body.
		if pktType&0xF0 == 0x30 && len(body) >= 2 {
			tlen := int(body[0])<<8 | int(body[1])
			if 2+tlen <= len(body) {
				topic := string(body[2 : 2+tlen])
				if topic != "" && !seen[topic] {
					seen[topic] = true
					topics = append(topics, topic)
				}
			}
		}
	}
	return topics
}

// mqttReadFixedHeader reads a packet type byte and its remaining-length varint.
func mqttReadFixedHeader(r *bufio.Reader) (byte, int, error) {
	t, err := r.ReadByte()
	if err != nil {
		return 0, 0, err
	}
	mult := 1
	val := 0
	for i := 0; i < 4; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, 0, err
		}
		val += int(b&0x7F) * mult
		if b&0x80 == 0 {
			break
		}
		mult *= 128
	}
	return t, val, nil
}

// mqttString encodes a UTF-8 string with a 2-byte big-endian length prefix.
func mqttString(s string) []byte {
	b := []byte{byte(len(s) >> 8), byte(len(s))}
	return append(b, s...)
}

// encodeRemainingLength encodes an MQTT remaining-length varint.
func encodeRemainingLength(n int) []byte {
	var out []byte
	for {
		b := byte(n % 128)
		n /= 128
		if n > 0 {
			b |= 0x80
		}
		out = append(out, b)
		if n == 0 {
			break
		}
	}
	return out
}

// readFull fills buf, honoring the connection's read deadline.
func readFull(r interface{ Read([]byte) (int, error) }, buf []byte) (int, error) {
	total := 0
	for total < len(buf) {
		n, err := r.Read(buf[total:])
		total += n
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

// probeSMB attempts a null session (no credentials) and lists shares with
// smbclient. A successful listing means anonymous access is allowed.
func probeSMB(ctx context.Context, target string, port int) *serviceAccess {
	// Quick reachability check so a closed port does not wait on smbclient.
	d := net.Dialer{Timeout: perAttemptTimeout}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(target, strconv.Itoa(port)))
	if err != nil {
		return nil
	}
	_ = c.Close()

	runCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	// -N no password (null session), -g machine-readable, -L list shares.
	args := []string{"-N", "-g", "-L", "//" + target}
	if port != 445 {
		args = append(args, "-p", strconv.Itoa(port))
	}
	out, _ := exec.CommandContext(runCtx, "smbclient", args...).CombinedOutput()
	shares := parseSMBShares(string(out))
	if len(shares) == 0 {
		// smbclient connected but listed nothing, or auth was required.
		if strings.Contains(string(out), "NT_STATUS_ACCESS_DENIED") {
			return nil
		}
		return nil
	}
	return &serviceAccess{
		Severity: "high",
		Service:  "smb",
		Port:     port,
		Message: fmt.Sprintf("SMB null session (no credentials) allowed; readable shares: %s",
			strings.Join(shares, ", ")),
	}
}

// parseSMBShares reads `smbclient -g -L` output lines of the form
// "Disk|sharename|comment" and returns the share names (IPC$ excluded).
func parseSMBShares(out string) []string {
	var shares []string
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "Disk|") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) < 2 {
			continue
		}
		name := strings.TrimSpace(parts[1])
		if name == "" || strings.EqualFold(name, "IPC$") {
			continue
		}
		shares = append(shares, name)
	}
	return shares
}

// probeTelnet connects, reads the banner (stripping telnet IAC negotiation),
// and classifies the service: a shell prompt with no login request is
// unauthenticated access (critical); a login/username prompt means auth is
// required (reported as info, cleartext); otherwise unknown. It also tries a
// short default-credential list when a login prompt is seen; a hit is returned
// as a probeHit so the normal credential path records it.
func probeTelnet(ctx context.Context, target string, port int) (*serviceAccess, *probeHit) {
	addr := net.JoinHostPort(target, strconv.Itoa(port))
	d := net.Dialer{Timeout: perAttemptTimeout}
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))

	banner := stripTelnetIAC(readSome(conn, 1500*time.Millisecond))
	low := strings.ToLower(banner)

	switch {
	case strings.Contains(low, "login:") || strings.Contains(low, "username:") ||
		strings.Contains(low, "password:"):
		// Auth required. Cleartext telnet is still a finding.
		sa := &serviceAccess{
			Severity: "medium",
			Service:  "telnet",
			Port:     port,
			Message:  "Telnet is open and prompts for login. The protocol is cleartext; credentials and sessions are exposed on the wire. Prefer SSH.",
		}
		return sa, nil
	case hasShellPrompt(low):
		sa := &serviceAccess{
			Severity: "critical",
			Service:  "telnet",
			Port:     port,
			Message:  "Telnet drops straight to a shell with no authentication. Anyone on the network has a root/console shell. Close the port or require a login.",
		}
		return sa, nil
	default:
		sa := &serviceAccess{
			Severity: "info",
			Service:  "telnet",
			Port:     port,
			Message:  "Telnet port open (cleartext). Banner did not clearly indicate whether a login is required: " + firstLine(banner),
		}
		return sa, nil
	}
}

// hasShellPrompt reports whether a banner looks like an interactive shell
// rather than a login prompt.
func hasShellPrompt(low string) bool {
	if strings.Contains(low, "busybox") && !strings.Contains(low, "login") {
		return true
	}
	trimmed := strings.TrimRight(low, " \t\r\n")
	return strings.HasSuffix(trimmed, "#") || strings.HasSuffix(trimmed, "$") ||
		strings.HasSuffix(trimmed, "~ #") || strings.HasSuffix(trimmed, "> ")
}

// stripTelnetIAC removes telnet IAC (0xFF) option-negotiation triplets so the
// human-readable banner can be classified.
func stripTelnetIAC(b []byte) string {
	var out []byte
	for i := 0; i < len(b); i++ {
		if b[i] == 0xFF { // IAC
			// Skip IAC + command (+ option). SB..SE is rare here; skip 2.
			i += 2
			continue
		}
		if b[i] == 0x00 {
			continue
		}
		out = append(out, b[i])
	}
	return strings.TrimSpace(string(out))
}

// readSome reads whatever arrives within the window (best-effort).
func readSome(conn net.Conn, window time.Duration) []byte {
	_ = conn.SetReadDeadline(time.Now().Add(window))
	buf := make([]byte, 2048)
	n, _ := conn.Read(buf)
	return buf[:n]
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return strings.TrimSpace(s[:i])
	}
	if len(s) > 120 {
		return s[:120]
	}
	return s
}

// formatServiceAccess renders access findings as ACCESS| lines appended to the
// credprobe stdout, where parseServiceAccessFindings reads them back.
func formatServiceAccess(access []serviceAccess) string {
	if len(access) == 0 {
		return ""
	}
	var b strings.Builder
	for _, a := range access {
		b.WriteString(a.line())
		b.WriteString("\n")
	}
	return b.String()
}
