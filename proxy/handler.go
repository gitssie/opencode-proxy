package proxy

import (
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/opencode-proxy/shared"
)

// Handle proxies a single client connection through to the upstream PostgreSQL
// server. It authenticates the client (via the provided Authenticator), connects
// to the backend using the service credentials, injects a per-user RLS session
// variable, and then relays messages bidirectionally until either side closes.
func Handle(client net.Conn, cfg *shared.Config, authenticator shared.Authenticator) {
	defer client.Close()
	client.SetDeadline(time.Now().Add(10 * time.Second))
	log.Printf("client %s connected", client.RemoteAddr())

	be := pgproto3.NewBackend(client, client)

	// ── Phase 1: Read client startup ──
	raw, err := be.ReceiveStartupMessage()
	if err != nil {
		log.Printf("startup: %v", err)
		return
	}
	startup, ok := raw.(*pgproto3.StartupMessage)
	if !ok {
		sendErr(be, "startup message expected")
		return
	}
	db := startup.Parameters["database"]
	if db == "" {
		db = cfg.ServiceDB
	}

	// ── Phase 2: Authenticate client (cleartext) ──
	be.Send(&pgproto3.AuthenticationCleartextPassword{})

	pwMsg, err := be.Receive()
	if err != nil {
		log.Printf("password recv: %v", err)
		return
	}
	passwordMsg, ok := pwMsg.(*pgproto3.PasswordMessage)
	if !ok {
		sendErr(be, "password message expected")
		return
	}

	userID, err := authenticator.Verify(passwordMsg.Password)
	if err != nil {
		log.Printf("auth failed: %v", err)
		sendErr(be, "password authentication failed")
		return
	}
	log.Printf("client %s authenticated as userID=%s", client.RemoteAddr(), userID)

	// ── Phase 3: Connect to real PG ──
	backend, err := net.DialTimeout("tcp", cfg.Backend, 10*time.Second)
	if err != nil {
		sendErr(be, "database unavailable")
		return
	}
	defer backend.Close()
	client.SetDeadline(time.Time{}) // clear deadline

	fe := pgproto3.NewFrontend(backend, backend)

	fe.Send(&pgproto3.StartupMessage{
		ProtocolVersion: pgproto3.ProtocolVersionNumber,
		Parameters: map[string]string{
			"user":     cfg.ServiceUser,
			"database": db,
		},
	})

	// ── Phase 4: Backend auth ──
	// AuthBackend, SaslAuth, and DrainUntilReady are defined in proxy/auth.go.
	if err := AuthBackend(fe, cfg.ServiceUser, cfg.ServicePass); err != nil {
		log.Printf("backend auth: %v", err)
		sendErr(be, "internal error")
		return
	}

	// ── Phase 5: Inject RLS session variable ──
	fe.Send(&pgproto3.Query{
		String: fmt.Sprintf("SELECT set_config('app.current_user_id', '%s', false)", SanitizeSQL(userID)),
	})
	if err := DrainUntilReady(fe); err != nil {
		log.Printf("set session: %v", err)
		return
	}

	// ── Phase 6: Confirm client ──
	be.Send(&pgproto3.AuthenticationOk{})
	be.Send(&pgproto3.ParameterStatus{Name: "server_version", Value: "16"})
	be.Send(&pgproto3.ParameterStatus{Name: "standard_conforming_strings", Value: "on"})
	be.Send(&pgproto3.ReadyForQuery{TxStatus: 'I'})

	log.Printf("client %s relay active", client.RemoteAddr())

	// ── Phase 7: Relay ──
	var wg sync.WaitGroup
	wg.Add(2)
	quit := make(chan struct{})

	go func() {
		defer wg.Done()
		for {
			msg, err := be.Receive()
			if err != nil {
				close(quit)
				return
			}
			select {
			case <-quit:
				return
			default:
			}
			fe.Send(msg)
		}
	}()

	go func() {
		defer wg.Done()
		for {
			msg, err := fe.Receive()
			if err != nil {
				close(quit)
				return
			}
			select {
			case <-quit:
				return
			default:
			}
			be.Send(msg)
		}
	}()

	<-quit
	log.Printf("client %s disconnected", client.RemoteAddr())
}

// NewListener creates a net.Listener based on the configuration. If both TLSCert
// and TLSKey are set, it returns a TLS listener; otherwise it returns a plain TCP
// listener on cfg.Listen.
func NewListener(cfg *shared.Config) (net.Listener, error) {
	if cfg.TLSCert != "" && cfg.TLSKey != "" {
		cert, err := tls.LoadX509KeyPair(cfg.TLSCert, cfg.TLSKey)
		if err != nil {
			return nil, fmt.Errorf("tls: load key pair: %w", err)
		}
		tlsCfg := &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12,
		}
		return tls.Listen("tcp", cfg.Listen, tlsCfg)
	}
	return net.Listen("tcp", cfg.Listen)
}

// sendErr sends a FATAL error response to the client backend connection.
func sendErr(be *pgproto3.Backend, msg string) {
	be.Send(&pgproto3.ErrorResponse{
		Severity: "FATAL",
		Code:     "XX000",
		Message:  msg,
	})
}
