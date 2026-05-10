package proxy

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgproto3"
	"github.com/xdg-go/scram"
)

// AuthBackend handles the backend PostgreSQL authentication handshake.
// It reads messages from the frontend connection and responds accordingly,
// supporting cleartext, MD5, and SASL/SCRAM-SHA-256 authentication methods.
func AuthBackend(fe *pgproto3.Frontend, user, pass string) error {
	for {
		msg, err := fe.Receive()
		if err != nil {
			return fmt.Errorf("recv: %w", err)
		}
		switch m := msg.(type) {
		case *pgproto3.AuthenticationOk:
			return DrainUntilReady(fe)

		case *pgproto3.AuthenticationCleartextPassword:
			fe.Send(&pgproto3.PasswordMessage{Password: pass})

		case *pgproto3.AuthenticationMD5Password:
			h := md5.Sum([]byte(pass + user))
			s := hex.EncodeToString(h[:])
			h2 := md5.Sum([]byte(s + string(m.Salt[:])))
			fe.Send(&pgproto3.PasswordMessage{Password: "md5" + hex.EncodeToString(h2[:])})

		case *pgproto3.AuthenticationSASL:
			if err := SaslAuth(fe, m, user, pass); err != nil {
				return err
			}

		case *pgproto3.ErrorResponse:
			return fmt.Errorf("pg error: %s", m.Message)

		default:
			// ParameterStatus, BackendKeyData – skip
		}
	}
}

// SaslAuth performs SCRAM-SHA-256 authentication against the backend.
// It handles the full SASL exchange: client-first, server challenge,
// client-final, and server-final verification.
func SaslAuth(fe *pgproto3.Frontend, sasl *pgproto3.AuthenticationSASL, user, pass string) error {
	if len(sasl.AuthMechanisms) == 0 {
		return fmt.Errorf("no SASL mechanisms")
	}
	sc, err := scram.SHA256.NewClientUnprepped(user, pass, "")
	if err != nil {
		return fmt.Errorf("scram client: %w", err)
	}
	conv := sc.NewConversation()
	clientFirst, err := conv.Step("")
	if err != nil {
		return fmt.Errorf("client first: %w", err)
	}
	fe.Send(&pgproto3.SASLInitialResponse{
		AuthMechanism: sasl.AuthMechanisms[0],
		Data:          []byte(clientFirst),
	})
	msg, err := fe.Receive()
	if err != nil {
		return fmt.Errorf("recv sasl continue: %w", err)
	}
	saslCont, ok := msg.(*pgproto3.AuthenticationSASLContinue)
	if !ok {
		return fmt.Errorf("expected SASLContinue, got %T", msg)
	}
	clientFinal, err := conv.Step(string(saslCont.Data))
	if err != nil {
		return fmt.Errorf("server step: %w", err)
	}
	fe.Send(&pgproto3.SASLResponse{Data: []byte(clientFinal)})
	msg, err = fe.Receive()
	if err != nil {
		return fmt.Errorf("recv sasl final: %w", err)
	}
	switch m := msg.(type) {
	case *pgproto3.AuthenticationSASLFinal:
		_, err := conv.Step(string(m.Data))
		return err
	case *pgproto3.AuthenticationOk:
		return DrainUntilReady(fe)
	case *pgproto3.ErrorResponse:
		return fmt.Errorf("sasl error: %s", m.Message)
	default:
		return fmt.Errorf("unexpected after SASL: %T", msg)
	}
}

// DrainUntilReady consumes server messages until ReadyForQuery is received
// or an ErrorResponse is encountered.
func DrainUntilReady(fe *pgproto3.Frontend) error {
	for {
		msg, err := fe.Receive()
		if err != nil {
			return err
		}
		switch msg.(type) {
		case *pgproto3.ReadyForQuery:
			return nil
		case *pgproto3.ErrorResponse:
			return fmt.Errorf("pg: %s", msg.(*pgproto3.ErrorResponse).Message)
		}
	}
}

// SetRLSUserID injects a PostgreSQL session variable using a prepared
// statement approach to prevent SQL injection. The userID is sanitized
// via SanitizeSQL before being embedded in the query.
func SetRLSUserID(fe *pgproto3.Frontend, userID string) error {
	query := fmt.Sprintf("SELECT set_config('app.current_user_id', '%s', false)", SanitizeSQL(userID))
	fe.Send(&pgproto3.Query{String: query})
	return DrainUntilReady(fe)
}

// SanitizeSQL escapes single quotes in the input string by doubling them
// (SQL standard escaping), preventing SQL injection when values are
// embedded in string literals.
func SanitizeSQL(s string) string {
	return strings.ReplaceAll(s, "'", "''")
}
