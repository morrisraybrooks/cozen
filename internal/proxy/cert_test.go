package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirupsen/logrus"
)

func TestNewCertificateAuthority(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	if ca == nil {
		t.Fatal("CA is nil")
	}

	if ca.RootCert == nil {
		t.Fatal("Root certificate is nil")
	}

	if ca.RootKey == nil {
		t.Fatal("Root key is nil")
	}

	if len(ca.RootCertPEM) == 0 {
		t.Fatal("Root cert PEM is empty")
	}

	if len(ca.RootKeyPEM) == 0 {
		t.Fatal("Root key PEM is empty")
	}

	// Check that root cert is a CA
	if !ca.RootCert.IsCA {
		t.Error("Root certificate should be a CA")
	}

	// Check cert directory
	if ca.GetCertDir() != tmpDir {
		t.Errorf("Expected cert dir %s, got %s", tmpDir, ca.GetCertDir())
	}
}

func TestGenerateCertificate(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	// Test generating certificate for a domain
	testDomains := []string{
		"example.com",
		"test.example.com",
		"192.168.1.1",
		"localhost",
		"example.com:443",
	}

	for _, domain := range testDomains {
		cert, err := ca.GenerateCertificate(domain)
		if err != nil {
			t.Errorf("Failed to generate cert for %s: %v", domain, err)
			continue
		}

		if cert == nil {
			t.Errorf("Cert is nil for %s", domain)
			continue
		}

		if cert.Cert == nil {
			t.Errorf("Cert.Cert is nil for %s", domain)
			continue
		}

		if cert.Key == nil {
			t.Errorf("Cert.Key is nil for %s", domain)
			continue
		}

		if len(cert.CertPEM) == 0 {
			t.Errorf("CertPEM is empty for %s", domain)
			continue
		}

		if len(cert.KeyPEM) == 0 {
			t.Errorf("KeyPEM is empty for %s", domain)
			continue
		}

		// Verify the certificate can be parsed
		parsedCert, err := x509.ParseCertificate(cert.Cert.Raw)
		if err != nil {
			t.Errorf("Failed to parse certificate for %s: %v", domain, err)
			continue
		}

		// Verify it's signed by our root CA
		if err := parsedCert.CheckSignatureFrom(ca.RootCert); err != nil {
			t.Errorf("Certificate for %s not signed by root CA: %v", domain, err)
			continue
		}

		// Check DNS names
		if len(parsedCert.DNSNames) == 0 {
			t.Errorf("No DNS names in certificate for %s", domain)
		}

		t.Logf("Successfully generated certificate for %s with DNS names: %v", domain, parsedCert.DNSNames)
	}
}

func TestCertificateCaching(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	// Generate certificate twice for the same domain
	domain := "example.com"
	
	cert1, err := ca.GenerateCertificate(domain)
	if err != nil {
		t.Fatalf("Failed to generate first cert: %v", err)
	}

	cert2, err := ca.GenerateCertificate(domain)
	if err != nil {
		t.Fatalf("Failed to generate second cert: %v", err)
	}

	// They should be the same (cached)
	if cert1 != cert2 {
		t.Error("Certificate caching not working - got different certs")
	}

	// Check cache stats
	stats := ca.GetStats()
	if cached, ok := stats["cached_certs"].(int); !ok || cached != 1 {
		t.Errorf("Expected 1 cached cert, got %v", stats["cached_certs"])
	}
}

func TestTLSCertificate(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	// Generate certificate
	cert, err := ca.GenerateCertificate("example.com")
	if err != nil {
		t.Fatalf("Failed to generate cert: %v", err)
	}

	// Try to create TLS certificate
	tlsCert, err := tls.X509KeyPair(cert.CertPEM, cert.KeyPEM)
	if err != nil {
		t.Fatalf("Failed to create TLS cert: %v", err)
	}

	// Verify we can create a TLS config
	config := &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		ClientAuth:   tls.NoClientCert,
	}

	if len(config.Certificates) != 1 {
		t.Error("Expected 1 certificate in TLS config")
	}
}

func TestGetRootCertPEM(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	pem := ca.GetRootCertPEM()
	if len(pem) == 0 {
		t.Fatal("Root cert PEM is empty")
	}

	// Verify it's valid PEM
	// Should start with -----BEGIN CERTIFICATE-----
	pemStr := string(pem)
	if len(pemStr) < 27 || pemStr[:27] != "-----BEGIN CERTIFICATE-----" {
		t.Error("Root cert PEM doesn't have correct header")
	}
}

func TestClearCache(t *testing.T) {
	// Create temp directory for certs
	tmpDir, err := os.MkdirTemp("", "cozen-cert-test")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	logger := logrus.New().WithField("test", "cert")
	ca, err := NewCertificateAuthority(tmpDir, logger)
	if err != nil {
		t.Fatalf("Failed to create CA: %v", err)
	}

	// Generate some certificates
	for i := 0; i < 5; i++ {
		_, err := ca.GenerateCertificate(filepath.Join("test", string(rune('a'+i)))+".com")
		if err != nil {
			t.Fatalf("Failed to generate cert: %v", err)
		}
	}

	// Check cache size
	stats := ca.GetStats()
	if cached, ok := stats["cached_certs"].(int); !ok || cached != 5 {
		t.Errorf("Expected 5 cached certs, got %v", stats["cached_certs"])
	}

	// Clear cache
	ca.ClearCache()

	// Check cache is empty
	stats = ca.GetStats()
	if cached, ok := stats["cached_certs"].(int); !ok || cached != 0 {
		t.Errorf("Expected 0 cached certs after clear, got %v", stats["cached_certs"])
	}
}

func TestSanitizeFilename(t *testing.T) {
	// Test basic sanitization
	tests := []struct {
		input    string
		contains string // check if result contains this substring
	}{
		{"example.com", "example_com"},
		{"example.com:443", "example_com_443"},
		{"test.example.com/path", "test_example_com_path"},
		{"localhost", "localhost"},
		{"192.168.1.1", "192_168_1_1"},
		{"example.com?query=1", "example_com_query_1"},
		{"user@example.com", "user_example_com"},
		{"", ""},
	}

	for _, tt := range tests {
		result := sanitizeFilename(tt.input)
		if tt.contains != "" && !strings.Contains(result, tt.contains) {
			t.Errorf("sanitizeFilename(%q) = %q, expected to contain %q", tt.input, result, tt.contains)
		}
		// Make sure result is safe for filenames
		for _, char := range result {
			if char == '/' || char == '\\' || char == ':' || char == '*' || char == '?' || char == '"' || char == '<' || char == '>' || char == '|' {
				t.Errorf("sanitizeFilename(%q) = %q contains unsafe character %c", tt.input, result, char)
			}
		}
	}

	// Test long filename truncation
	longInput := "a.very.long.domain.name.that.should.be.truncated.because.it.is.too.long.for.a.filename.example.com"
	result := sanitizeFilename(longInput)
	if len(result) > 64 {
		t.Errorf("sanitizeFilename(%q) should be truncated to <= 64 chars, got %d", longInput, len(result))
	}
}
