// Copyright The Orca Authors
// SPDX-License-Identifier: Apache-2.0

package handshake_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	orca "github.com/orca-ae/orca-sdk-go"
	"github.com/orca-ae/orca-sdk-go/option"
)

// Issue a short-lived loopback certificate. Only the public CA is passed to
// the client. Neither the system trust store nor client groups are changed.
func certificates(t *testing.T) ([]byte, tls.Certificate, tls.Certificate) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test CA"},
		NotBefore:             time.Now().Add(-time.Minute),
		NotAfter:              time.Now().Add(time.Hour),
		IsCA:                  true,
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageCertSign,
	}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	if err != nil {
		t.Fatal(err)
	}
	// Use the generated SubjectKeyId as the leaf's AuthorityKeyId.
	ca, err = x509.ParseCertificate(root)
	if err != nil {
		t.Fatal(err)
	}
	leafPub, leafKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		NotBefore:    ca.NotBefore,
		NotAfter:     ca.NotAfter,
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1), net.IPv6loopback},
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	issue := func() tls.Certificate {
		der, err := x509.CreateCertificate(rand.Reader, leaf, ca, leafPub, key)
		if err != nil {
			t.Fatal(err)
		}
		return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: leafKey}
	}
	valid := issue()
	leaf.SerialNumber = big.NewInt(3)
	leaf.IPAddresses = []net.IP{net.ParseIP("192.0.2.1")}
	return root, valid, issue()
}

func TestTLSHandshake(t *testing.T) {
	root, cert, wrongHost := certificates(t)
	_, untrusted, _ := certificates(t)
	// This package runs in its own test process. Use the standard verifier
	// with a private trust pool even on platforms that ignore SSL_CERT_FILE.
	rootCert, err := x509.ParseCertificate(root)
	if err != nil {
		t.Fatal(err)
	}
	testRoots.AddCert(rootCert)

	const hybrid = tls.X25519MLKEM768
	for _, tc := range []struct {
		name   string
		groups []tls.CurveID
		want   tls.CurveID
		cert   tls.Certificate
	}{
		{"hybrid-only", []tls.CurveID{hybrid}, hybrid, cert},
		{"mixed", []tls.CurveID{hybrid, tls.X25519}, hybrid, cert},
		{"server-defaults", nil, hybrid, cert},
		{"classical-only", []tls.CurveID{tls.X25519}, tls.X25519, cert},
		{"untrusted", []tls.CurveID{hybrid}, 0, untrusted},
		{"wrong-host", []tls.CurveID{hybrid}, 0, wrongHost},
	} {
		t.Run(tc.name, func(t *testing.T) {
			url := startServer(t, tc.cert, tc.groups, tc.want)
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			client, err := orca.New(option.WithBaseURL(url), option.WithAPIKey("test-key"), option.WithMaxRetries(0))
			if err != nil {
				t.Fatal(err)
			}
			agent, err := client.Agents.Get(ctx, "agent-1", orca.AgentGetParams{})
			if tc.want == 0 {
				assertCertificateError(t, tc.name, err)
			} else if err != nil {
				t.Fatal(err)
			} else if agent.ID != "agent-1" {
				t.Fatalf("agent ID = %q", agent.ID)
			}
			stream := client.Sessions.Events.Stream(ctx, "session-1", orca.SessionEventStreamParams{})
			defer func() {
				if err := stream.Close(); err != nil {
					t.Errorf("close event stream: %v", err)
				}
			}()
			if tc.want == 0 {
				assertCertificateError(t, tc.name, stream.Err())
				return
			}
			if !stream.Next() || stream.Current().ID != "evt-1" || stream.Next() || stream.Err() != nil {
				t.Fatalf("expected one evt-1 event, got %+v, error %v", stream.Current(), stream.Err())
			}
		})
	}
}

func assertCertificateError(t *testing.T, name string, err error) {
	t.Helper()
	var unknown x509.UnknownAuthorityError
	var mismatch x509.HostnameError
	if name == "wrong-host" {
		if !errors.As(err, &mismatch) {
			t.Fatalf("expected hostname error, got %v", err)
		}
	} else if !errors.As(err, &unknown) {
		t.Fatalf("expected unknown authority, got %v", err)
	}
}

var testRoots = x509.NewCertPool()

func TestMain(m *testing.M) {
	if err := os.Setenv("GODEBUG", os.Getenv("GODEBUG")+",x509usefallbackroots=1"); err != nil {
		panic(err)
	}
	x509.SetFallbackRoots(testRoots)
	os.Exit(m.Run())
}

// A zero expected group means the client must reject the certificate
// before sending any HTTP request.
func startServer(t *testing.T, cert tls.Certificate, groups []tls.CurveID, want tls.CurveID) string {
	t.Helper()
	// Close each connection so the stream also requires a fresh handshake.
	seen := make(map[string]int)
	var mu sync.Mutex
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		t.Logf("%s %s: %s %s", r.Method, r.URL.Path, tls.VersionName(r.TLS.Version), r.TLS.CurveID)
		if want == 0 || r.TLS.Version != tls.VersionTLS13 || r.TLS.CurveID != want {
			t.Errorf("unexpected handshake, want TLS 1.3 group %v", want)
		}
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "test-key" {
			t.Error("unexpected method or credentials")
		}
		seen[r.URL.Path]++
		w.Header().Set("Connection", "close")
		var body string
		switch r.URL.Path {
		case "/v1/agents/agent-1":
			w.Header().Set("Content-Type", "application/json")
			body = `{"id":"agent-1","type":"agent","name":"loopback"}`
		case "/v1/sessions/session-1/events/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			body = "event: agent.message\n" +
				`data: {"id":"evt-1","type":"agent.message","processed_at":null,"content":[]}` + "\n\n"
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if _, err := io.WriteString(w, body); err != nil {
			t.Errorf("write %s response: %v", r.URL.Path, err)
		}
	}))
	srv.TLS = &tls.Config{
		MinVersion:       tls.VersionTLS13,
		MaxVersion:       tls.VersionTLS13,
		CurvePreferences: groups,
		Certificates:     []tls.Certificate{cert},
	}
	// The server can prefer a hybrid even when the client lists
	// X25519 first. Check the offer separately from the result.
	if groups == nil || len(groups) > 1 {
		srv.TLS.GetConfigForClient = func(hello *tls.ClientHelloInfo) (*tls.Config, error) {
			h := slices.Index(hello.SupportedCurves, tls.X25519MLKEM768)
			x := slices.Index(hello.SupportedCurves, tls.X25519)
			t.Logf("ClientHello supported groups: %v", hello.SupportedCurves)
			if h < 0 || x < 0 || h > x {
				t.Errorf("expected hybrid before X25519 in %v", hello.SupportedCurves)
			}
			return nil, nil
		}
	}
	srv.StartTLS()

	t.Cleanup(func() {
		srv.Close()
		mu.Lock()
		defer mu.Unlock()
		if want != 0 && (seen["/v1/agents/agent-1"] != 1 || seen["/v1/sessions/session-1/events/stream"] != 1) {
			t.Fatalf("incomplete or repeated requests: %v", seen)
		}
	})
	return srv.URL
}
