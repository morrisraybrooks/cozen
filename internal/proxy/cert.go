// Package proxy provides MITM proxy functionality for Cozen
// This file handles certificate generation for HTTPS MITM interception
package proxy

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// CertificateAuthority represents a CA for generating intercepting certificates
type CertificateAuthority struct {
	// Root certificate and private key
	RootCert     *x509.Certificate
	RootKey      *rsa.PrivateKey
	RootCertPEM  []byte
	RootKeyPEM   []byte
	
	// Certificate cache for domains
	certCache    map[string]*tlsCert
	certCacheMu  sync.RWMutex
	
	// Storage for certificates
	certDir      string
	
	// Configuration
	CertValidity time.Duration
	KeySize      int
	
	logger      *logrus.Entry
}

// tlsCert holds a certificate and its private key
type tlsCert struct {
	CertPEM []byte
	KeyPEM  []byte
	Cert    *x509.Certificate
	Key     *rsa.PrivateKey
}

// NewCertificateAuthority creates a new CA for MITM proxy
func NewCertificateAuthority(certDir string, logger *logrus.Entry) (*CertificateAuthority, error) {
	if certDir == "" {
		certDir = filepath.Join(os.TempDir(), "cozen-certs")
	}
	
	// Ensure cert directory exists
	if err := os.MkdirAll(certDir, 0700); err != nil {
		return nil, fmt.Errorf("failed to create cert directory: %w", err)
	}

	ca := &CertificateAuthority{
		certCache:   make(map[string]*tlsCert),
		certDir:     certDir,
		CertValidity: 365 * 24 * time.Hour, // 1 year
		KeySize:     2048,
		logger:      logger.WithField("component", "cert_auth"),
	}

	// Generate or load root CA
	if err := ca.generateRootCA(); err != nil {
		return nil, fmt.Errorf("failed to generate root CA: %w", err)
	}

	ca.logger.WithFields(logrus.Fields{
		"cert_dir": certDir,
		"subject":  ca.RootCert.Subject.String(),
	}).Info("Certificate Authority initialized")

	return ca, nil
}

// generateRootCA generates a self-signed root CA certificate
func (ca *CertificateAuthority) generateRootCA() error {
	// Generate private key
	privateKey, err := rsa.GenerateKey(rand.Reader, ca.KeySize)
	if err != nil {
		return fmt.Errorf("failed to generate private key: %w", err)
	}

	// Create certificate template
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject: pkix.Name{
			Organization: []string{"Cozen Proxy"},
			CommonName:   "Cozen Root CA",
		},
		NotBefore:             time.Now(),
		NotAfter:              time.Now().Add(10 * 365 * 24 * time.Hour), // 10 years
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
	}

	// Create certificate
	certDER, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return fmt.Errorf("failed to create certificate: %w", err)
	}

	// Encode to PEM
	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: certDER,
	})

	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	})

	// Parse the certificate
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return fmt.Errorf("failed to parse certificate: %w", err)
	}

	ca.RootCert = cert
	ca.RootKey = privateKey
	ca.RootCertPEM = certPEM
	ca.RootKeyPEM = keyPEM

	// Save root CA to disk
	if err := ca.saveRootCA(); err != nil {
		ca.logger.WithError(err).Warn("Failed to save root CA to disk")
	}

	return nil
}

// saveRootCA saves the root CA certificate and key to disk
func (ca *CertificateAuthority) saveRootCA() error {
	certPath := filepath.Join(ca.certDir, "root-ca.crt")
	keyPath := filepath.Join(ca.certDir, "root-ca.key")

	if err := os.WriteFile(certPath, ca.RootCertPEM, 0644); err != nil {
		return fmt.Errorf("failed to write cert: %w", err)
	}

	if err := os.WriteFile(keyPath, ca.RootKeyPEM, 0600); err != nil {
		return fmt.Errorf("failed to write key: %w", err)
	}

	ca.logger.WithFields(logrus.Fields{
		"cert_path": certPath,
		"key_path":  keyPath,
	}).Debug("Root CA saved to disk")

	return nil
}

// GenerateCertificate generates a certificate for a specific domain
func (ca *CertificateAuthority) GenerateCertificate(domain string) (*tlsCert, error) {
	// Check cache first
	ca.certCacheMu.RLock()
	if cert, ok := ca.certCache[domain]; ok {
		ca.certCacheMu.RUnlock()
		return cert, nil
	}
	ca.certCacheMu.RUnlock()

	// Generate new certificate
	cert, err := ca.generateDomainCertificate(domain)
	if err != nil {
		return nil, err
	}

	// Cache the certificate
	ca.certCacheMu.Lock()
	ca.certCache[domain] = cert
	ca.certCacheMu.Unlock()

	// Save to disk
	go ca.saveCertificate(domain, cert)

	return cert, nil
}

// generateDomainCertificate generates a certificate for a specific domain
func (ca *CertificateAuthority) generateDomainCertificate(domain string) (*tlsCert, error) {
	// Generate private key
	privateKey, err := rsa.GenerateKey(rand.Reader, ca.KeySize)
	if err != nil {
		return nil, fmt.Errorf("failed to generate private key: %w", err)
	}

	// Parse domain
	host := domain
	if _, _, err := net.SplitHostPort(domain); err == nil {
		// domain already includes port, extract just the host
		host, _, _ = net.SplitHostPort(domain)
	}

	// Create certificate template
	template := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject: pkix.Name{
			Organization: []string{"Cozen Proxy"},
			CommonName:   host,
		},
		NotBefore:   time.Now(),
		NotAfter:    time.Now().Add(ca.CertValidity),
		KeyUsage:    x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		DNSNames:    []string{host, fmt.Sprintf("*.%s", host)},
		IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
	}

	// Create certificate signed by root CA
	certDER, err := x509.CreateCertificate(rand.Reader, template, ca.RootCert, &privateKey.PublicKey, ca.RootKey)
	if err != nil {
		return nil, fmt.Errorf("failed to create certificate: %w", err)
	}

	// Parse the certificate
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		return nil, fmt.Errorf("failed to parse certificate: %w", err)
	}

	// Encode to PEM
	certPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "CERTIFICATE",
		Bytes: certDER,
	})

	keyPEM := pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(privateKey),
	})

	tlsCert := &tlsCert{
		CertPEM: certPEM,
		KeyPEM:  keyPEM,
		Cert:    cert,
		Key:     privateKey,
	}

	ca.logger.WithFields(logrus.Fields{
		"domain": domain,
		"common_name": cert.Subject.CommonName,
		"expires": cert.NotAfter.Format(time.RFC3339),
	}).Debug("Generated certificate for domain")

	return tlsCert, nil
}

// saveCertificate saves a domain certificate to disk
func (ca *CertificateAuthority) saveCertificate(domain string, cert *tlsCert) error {
	// Sanitize domain for filename
	filename := sanitizeFilename(domain)
	certPath := filepath.Join(ca.certDir, filename+".crt")
	keyPath := filepath.Join(ca.certDir, filename+".key")

	if err := os.WriteFile(certPath, cert.CertPEM, 0644); err != nil {
		return fmt.Errorf("failed to write cert: %w", err)
	}

	if err := os.WriteFile(keyPath, cert.KeyPEM, 0600); err != nil {
		return fmt.Errorf("failed to write key: %w", err)
	}

	return nil
}

// sanitizeFilename creates a safe filename from a domain
func sanitizeFilename(domain string) string {
	// Replace special characters
	filename := domain
	// Replace dots with underscores
	filename = strings.ReplaceAll(filename, ".", "_")
	filename = strings.ReplaceAll(filename, ":", "_")
	filename = strings.ReplaceAll(filename, "/", "_")
	filename = strings.ReplaceAll(filename, "?", "_")
	filename = strings.ReplaceAll(filename, "#", "_")
	filename = strings.ReplaceAll(filename, "[", "_")
	filename = strings.ReplaceAll(filename, "]", "_")
	filename = strings.ReplaceAll(filename, "@", "_")
	filename = strings.ReplaceAll(filename, " ", "_")
	filename = strings.ReplaceAll(filename, "=", "_")
	
	// Limit length
	if len(filename) > 64 {
		filename = filename[:64]
	}
	
	return filename
}

// GetRootCertPEM returns the root CA certificate in PEM format
func (ca *CertificateAuthority) GetRootCertPEM() []byte {
	return ca.RootCertPEM
}

// GetRootKeyPEM returns the root CA private key in PEM format
func (ca *CertificateAuthority) GetRootKeyPEM() []byte {
	return ca.RootKeyPEM
}

// GetCertDir returns the certificate directory
func (ca *CertificateAuthority) GetCertDir() string {
	return ca.certDir
}

// ClearCache clears the certificate cache
func (ca *CertificateAuthority) ClearCache() {
	ca.certCacheMu.Lock()
	defer ca.certCacheMu.Unlock()
	ca.certCache = make(map[string]*tlsCert)
}

// GetStats returns CA statistics
func (ca *CertificateAuthority) GetStats() map[string]interface{} {
	ca.certCacheMu.RLock()
	defer ca.certCacheMu.RUnlock()
	
	return map[string]interface{}{
		"cached_certs": len(ca.certCache),
		"cert_dir":     ca.certDir,
		"root_ca":     ca.RootCert.Subject.CommonName,
		"root_ca_expires": ca.RootCert.NotAfter.Format(time.RFC3339),
	}
}
