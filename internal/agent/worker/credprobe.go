package worker

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/ssh"
)

// defaultCreds is the short list of default/weak user:pass pairs the probe
// tries, one connection each. Deliberately small to stay fast and to avoid
// account lockouts: this is a default-credential check, not a brute-force.
var defaultCreds = []struct{ User, Pass string }{
	{"postgres", "postgres"},
	{"postgres", ""},
	{"postgres", "password"},
	{"cozen", "cozen"},
	{"admin", "admin"},
	{"root", "root"},
	{"root", "toor"},
}

// probeHit is one accepted login.
type probeHit struct {
	Service string
	User    string
	Pass    string
}

// perAttemptTimeout bounds a single connection attempt so one unreachable
// service cannot stall the whole probe.
const perAttemptTimeout = 3 * time.Second

// runCredentialProbe tries the default-credential list against the services
// it understands (PostgreSQL on 5432, SSH on 22) using native Go clients.
// It is fast -- a cracked PostgreSQL login returns in well under a second --
// and replaces the nmap brute that timed out before it could report. It
// stops at the first accepted pair per service ("firstonly").
func runCredentialProbe(ctx context.Context, target string) []probeHit {
	var hits []probeHit

	for _, c := range defaultCreds {
		if ctx.Err() != nil {
			break
		}
		if tryPostgres(ctx, target, c.User, c.Pass) {
			hits = append(hits, probeHit{"postgresql", c.User, c.Pass})
			break
		}
	}

	for _, c := range defaultCreds {
		if ctx.Err() != nil {
			break
		}
		if trySSH(ctx, target, c.User, c.Pass) {
			hits = append(hits, probeHit{"ssh", c.User, c.Pass})
			break
		}
	}

	return hits
}

// tryPostgres returns true if user/pass is accepted by PostgreSQL on target.
// It tries the user's own database and the default "postgres" database, since
// a login can be rejected only because the named database does not exist.
func tryPostgres(ctx context.Context, target, user, pass string) bool {
	for _, db := range []string{user, "postgres"} {
		attemptCtx, cancel := context.WithTimeout(ctx, perAttemptTimeout)
		dsn := fmt.Sprintf("postgres://%s:%s@%s:5432/%s?sslmode=prefer&connect_timeout=3",
			user, pass, target, db)
		conn, err := pgx.Connect(attemptCtx, dsn)
		cancel()
		if err == nil {
			_ = conn.Close(context.Background())
			return true
		}
		// "database does not exist" means the credentials were actually
		// accepted; the login passed, only the db name was wrong.
		if strings.Contains(strings.ToLower(err.Error()), "does not exist") {
			return true
		}
	}
	return false
}

// trySSH returns true if user/pass is accepted by SSH on target. A connection
// or auth failure (including password auth being disabled) returns false.
func trySSH(ctx context.Context, target, user, pass string) bool {
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.Password(pass)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
		Timeout:         perAttemptTimeout,
	}
	conn, err := ssh.Dial("tcp", target+":22", cfg)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// formatProbeOutput renders probe hits as lines parseCredentialFindings reads
// ("<service> <user>:<pass> - Valid credentials"), so the probe reuses the
// same finding path as the nmap-based parser.
func formatProbeOutput(hits []probeHit) string {
	if len(hits) == 0 {
		return "credential probe: no default or weak logins accepted\n"
	}
	var b strings.Builder
	for _, h := range hits {
		fmt.Fprintf(&b, "%s %s:%s - Valid credentials\n", h.Service, h.User, h.Pass)
	}
	return b.String()
}
