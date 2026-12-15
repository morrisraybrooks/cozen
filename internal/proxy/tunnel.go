// Package proxy provides MITM proxy functionality for Cozen
// This file handles HTTPS tunnel establishment for MITM interception
package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/sirupsen/logrus"
)

// HTTPS Tunnel implementation for MITM proxy
// This handles CONNECT requests and establishes TLS tunnels

// tunnelConfig holds configuration for a tunnel
type tunnelConfig struct {
	clientConn net.Conn
	targetHost string
	server     *Server
}

// handleHTTPSConnect establishes an HTTPS tunnel with MITM capability
func (s *Server) handleHTTPSConnect(w http.ResponseWriter, r *http.Request) {
	// Only handle CONNECT requests
	if r.Method != "CONNECT" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Extract target host
	targetHost := r.Host
	if targetHost == "" {
		http.Error(w, "No host specified", http.StatusBadRequest)
		return
	}

	// Check if blocked
	if s.isBlocked(r) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}

	s.logger.WithField("target", targetHost).Debug("Handling HTTPS CONNECT request")

	// Hijack the client connection
	hj, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "Hijacking not supported", http.StatusInternalServerError)
		return
	}

	clientConn, _, err := hj.Hijack()
	if err != nil {
		s.logger.WithError(err).Error("Failed to hijack connection")
		http.Error(w, "Failed to establish tunnel", http.StatusInternalServerError)
		return
	}
	defer clientConn.Close()

	// Write 200 Connection established
	_, err = clientConn.Write([]byte("HTTP/1.1 200 Connection Established\r\n\r\n"))
	if err != nil {
		s.logger.WithError(err).Error("Failed to write connection established")
		return
	}

	// Start the tunnel in a goroutine
	go s.establishTunnel(clientConn, targetHost)
}

// establishTunnel establishes the MITM tunnel for HTTPS
func (s *Server) establishTunnel(clientConn net.Conn, targetHost string) {
	// Generate certificate for this domain
	cert, err := s.certAuth.GenerateCertificate(targetHost)
	if err != nil {
		s.logger.WithError(err).WithField("target", targetHost).Error("Failed to generate certificate")
		clientConn.Close()
		return
	}

	// Parse host and port
	host, port, err := net.SplitHostPort(targetHost)
	if err != nil {
		// No port specified, use 443
		host = targetHost
		port = "443"
	}

	// Create TLS config for server side (terminating client TLS)
	tlsServerConfig, err := s.createTLSConfig(host, cert)
	if err != nil {
		s.logger.WithError(err).WithField("target", targetHost).Error("Failed to create TLS server config")
		clientConn.Close()
		return
	}

	// Wrap client connection with TLS
	tlsClientConn := tls.Server(clientConn, tlsServerConfig)
	defer tlsClientConn.Close()

	// Connect to target
	targetAddr := net.JoinHostPort(host, port)
	targetConn, err := net.DialTimeout("tcp", targetAddr, 30*time.Second)
	if err != nil {
		s.logger.WithError(err).WithField("target", targetAddr).Error("Failed to connect to target")
		return
	}
	defer targetConn.Close()

	// Create TLS config for client side (connecting to target)
	tlsClientConfig := &tls.Config{
		InsecureSkipVerify: true, // For MITM, we need to accept any certificate
		ServerName:         host,
	}

	// Wrap target connection with TLS
	tlsTargetConn := tls.Client(targetConn, tlsClientConfig)
	defer tlsTargetConn.Close()

	// Start bidirectional copying
	s.copyBidirectional(tlsClientConn, tlsTargetConn, targetHost)
}

// createTLSConfig creates a TLS config for the server side
func (s *Server) createTLSConfig(host string, cert *tlsCert) (*tls.Config, error) {
	tlsCert, err := tls.X509KeyPair(cert.CertPEM, cert.KeyPEM)
	if err != nil {
		return nil, fmt.Errorf("failed to create X509 key pair: %w", err)
	}

	return &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		ClientAuth:   tls.NoClientCert,
		// We act as the server, so we need these settings
		MinVersion: tls.VersionTLS12,
		ServerName: host,
	}, nil
}

// copyBidirectional copies data between two connections bidirectionally
func (s *Server) copyBidirectional(client, target net.Conn, targetHost string) {
	var wg sync.WaitGroup
	wg.Add(2)

	// Client -> Target
	go func() {
		defer wg.Done()
		s.copyUnidirectional(client, target, targetHost, "client_to_target")
	}()

	// Target -> Client
	go func() {
		defer wg.Done()
		s.copyUnidirectional(target, client, targetHost, "target_to_client")
	}()

	wg.Wait()
}

// copyUnidirectional copies data from src to dst
func (s *Server) copyUnidirectional(src, dst net.Conn, targetHost, direction string) {
	// Create a buffer
	buf := make([]byte, 32768)

	for {
		// Set read timeout
		src.SetReadDeadline(time.Now().Add(300 * time.Second))

		// Read from source
		n, err := src.Read(buf)
		if err != nil {
			if err != io.EOF && !strings.Contains(err.Error(), "use of closed network connection") {
				s.logger.WithError(err).WithFields(logrus.Fields{
					"target":    targetHost,
					"direction": direction,
				}).Debug("Connection read error")
			}
			break
		}

		if n > 0 {
			// Try to capture the data
			s.captureTunnelData(buf[:n], targetHost, direction)

			// Write to destination
			_, err = dst.Write(buf[:n])
			if err != nil {
				s.logger.WithError(err).WithFields(logrus.Fields{
					"target":    targetHost,
					"direction": direction,
				}).Debug("Connection write error")
				break
			}
		}
	}

	// Close connections on exit
	src.Close()
	dst.Close()
}

// captureTunnelData attempts to capture and log tunnel data
func (s *Server) captureTunnelData(data []byte, targetHost, direction string) {
	// Try to detect if this is TLS handshake or application data
	// For now, we'll just log that data is flowing
	
	// If we can decrypt, we would capture it here
	// For now, we'll just log the direction and size
	s.logger.WithFields(logrus.Fields{
		"target":    targetHost,
		"direction": direction,
		"size":      len(data),
	}).Debug("Tunnel data")

	// For TLS, we can't easily decrypt without the pre-master secret
	// So we'll just track that encrypted data is flowing
	// In a full MITM implementation, we would:
	// 1. Terminate client TLS with our certificate
	// 2. Initiate new TLS connection to target
	// 3. Decrypt and re-encrypt data
	// This is already being done in establishTunnel
}

// parseConnectRequest parses a CONNECT request and extracts the target
func parseConnectRequest(r *http.Request) (string, error) {
	if r.Method != "CONNECT" {
		return "", fmt.Errorf("not a CONNECT request")
	}

	if r.Host == "" {
		return "", fmt.Errorf("no host in CONNECT request")
	}

	return r.Host, nil
}

// isTLSHandshake checks if data is a TLS handshake
func isTLSHandshake(data []byte) bool {
	// TLS handshake starts with 0x16 (Handshake) or 0x17 (Application Data)
	// But content type is the first byte after TLS record header
	if len(data) < 3 {
		return false
	}

	// Check TLS record type (first byte)
	recordType := data[0]
	// TLS record types: 22 (Handshake), 23 (Application Data), etc.
	return recordType == 0x16 || recordType == 0x17 || recordType == 0x14 || recordType == 0x15
}

// tryDecodeTLS attempts to extract information from TLS traffic
func tryDecodeTLS(data []byte, direction string) (protocol string, version string) {
	if len(data) < 3 {
		return "", ""
	}

	// TLS record structure:
	// Byte 0: Content Type
	// Bytes 1-2: Version
	// Bytes 3-4: Length
	
	contentType := data[0]
	majorVersion := data[1]
	minorVersion := data[2]

	switch contentType {
	case 0x16:
		protocol = "TLS Handshake"
	case 0x17:
		protocol = "TLS Application Data"
	case 0x14:
		protocol = "TLS Change Cipher Spec"
	case 0x15:
		protocol = "TLS Alert"
	default:
		protocol = "Unknown TLS"
	}

	switch {
	case majorVersion == 3 && minorVersion == 0:
		version = "SSL 3.0"
	case majorVersion == 3 && minorVersion == 1:
		version = "TLS 1.0"
	case majorVersion == 3 && minorVersion == 2:
		version = "TLS 1.1"
	case majorVersion == 3 && minorVersion == 3:
		version = "TLS 1.2"
	case majorVersion == 3 && minorVersion == 4:
		version = "TLS 1.3"
	default:
		version = fmt.Sprintf("Unknown (%d.%d)", majorVersion, minorVersion)
	}

	return protocol, version
}

// DecryptTLS attempts to decrypt pre-captured TLS traffic.
// 
// NOTE: This function cannot decrypt TLS traffic without the session keys.
// The MITM proxy in this package intercepts live connections and can see
// decrypted traffic because it generates certificates on-the-fly. However,
// decrypting previously captured TLS traffic (e.g., from a pcap file) requires:
//   1. The client's pre-master secret (from SSLKEYLOGFILE)
//   2. The server's private key
//   3. Proper session tracking
// 
// For live interception, use the proxy server directly.
// For offline decryption, external tools like Wireshark with session keys are needed.
//
// This returns an error to make it clear that offline TLS decryption is not
// supported by the MITM proxy component.
func DecryptTLS(encrypted []byte, cert *tlsCert) ([]byte, error) {
	return nil, fmt.Errorf("TLS decryption of pre-captured traffic not supported: requires session keys. Use live MITM interception or external tools with SSLKEYLOGFILE")
}

// ReadLine reads a line from a bufio.Reader
func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(string(line), "\r\n"), nil
}

// WriteLine writes a line to a connection
func writeLine(conn net.Conn, line string) error {
	_, err := conn.Write([]byte(line + "\r\n"))
	return err
}

// PeekTLSVersion attempts to peek the TLS version from a connection
func peekTLSVersion(conn net.Conn) (string, error) {
	// Set read timeout
	conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	defer conn.SetReadDeadline(time.Time{})

	// Peek first few bytes
	buf := make([]byte, 3)
	n, err := conn.Read(buf)
	if err != nil {
		return "", err
	}
	defer func() {
		// Push back the bytes we read
		conn.(*net.TCPConn).Read(buf[:n])
	}()

	if n < 3 {
		return "", fmt.Errorf("not enough data to determine TLS version")
	}

	major := buf[1]
	minor := buf[2]

	switch {
	case major == 3 && minor == 0:
		return "SSL 3.0", nil
	case major == 3 && minor == 1:
		return "TLS 1.0", nil
	case major == 3 && minor == 2:
		return "TLS 1.1", nil
	case major == 3 && minor == 3:
		return "TLS 1.2", nil
	case major == 3 && minor == 4:
		return "TLS 1.3", nil
	default:
		return fmt.Sprintf("Unknown (%d.%d)", major, minor), nil
	}
}
