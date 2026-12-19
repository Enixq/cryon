package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type mailSender interface {
	Send(context.Context, string, string, string) error
}
type smtpSender struct{ host, port, user, password, from string }

// Disabled by default. Only an explicitly enabled, fully configured production
// environment can send mail. Tests inject an in-memory mailSender.
func configuredMailer() mailSender {
	if os.Getenv("CRYON_MAIL_ENABLED") != "true" {
		return nil
	}
	m := &smtpSender{host: os.Getenv("CRYON_SMTP_HOST"), port: os.Getenv("CRYON_SMTP_PORT"), user: os.Getenv("CRYON_SMTP_USER"), password: os.Getenv("CRYON_SMTP_PASSWORD"), from: os.Getenv("CRYON_MAIL_FROM")}
	if m.host == "" || m.port == "" || m.user == "" || m.password == "" {
		return nil
	}
	if _, err := mail.ParseAddress(m.from); err != nil {
		return nil
	}
	return m
}
func (m *smtpSender) Send(ctx context.Context, to, subject, body string) error {
	address, err := mail.ParseAddress(to)
	if err != nil || strings.ContainsAny(to+subject+m.from, "\r\n") {
		return fmt.Errorf("invalid email")
	}
	conn, err := (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(m.host, m.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = c.StartTLS(&tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}); err != nil {
		return err
	}
	if err = c.Auth(smtp.PlainAuth("", m.user, m.password, m.host)); err != nil {
		return err
	}
	from, _ := mail.ParseAddress(m.from)
	if from == nil {
		return fmt.Errorf("invalid sender")
	}
	if err = c.Mail(from.Address); err != nil {
		return err
	}
	if err = c.Rcpt(address.Address); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s", m.from, address.Address, subject, body)
	if err != nil {
		_ = w.Close()
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func (s *server) sendAccountAction(ctx context.Context, uid uuid.UUID, email, purpose string) error {
	if s.mailer == nil {
		return fmt.Errorf("mail unavailable")
	}
	var recent int
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT id FROM users WHERE id=$1 FOR UPDATE`, uid); err != nil {
		return err
	}
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM account_action_tokens WHERE user_id=$1 AND purpose=$2 AND created_at>now()-interval '1 hour'`, uid, purpose).Scan(&recent); err != nil {
		return err
	}
	if recent >= 3 {
		return fmt.Errorf("mail rate limit")
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return err
	}
	token := hex.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	id := uuid.New()
	_, err = tx.Exec(ctx, `INSERT INTO account_action_tokens(id,user_id,purpose,token_hash,expires_at) VALUES($1,$2,$3,$4,now()+interval '30 minutes')`, id, uid, purpose, hash[:])
	if err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	subject := "Cryon account verification"
	if purpose == "reset_password" {
		subject = "Cryon password recovery"
	}
	err = s.mailer.Send(ctx, email, subject, "Введите этот одноразовый код в Cryon. Код действует 30 минут. Никому не сообщайте его.\n\n"+token+"\n\nЕсли вы не запрашивали действие, проигнорируйте письмо.")
	if err != nil {
		_, _ = s.db.Exec(ctx, `UPDATE account_action_tokens SET used_at=now() WHERE id=$1`, id)
	}
	return err
}
func (s *server) requestRecovery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Email) > 254 {
		write(w, 400, nil)
		return
	}
	if s.mailer != nil {
		s.enqueueRecovery(strings.TrimSpace(in.Email))
	}
	// Exactly the same response for known/unknown email addresses and mail failures.
	write(w, 202, map[string]any{"accepted": true, "deliveryAvailable": s.mailer != nil})
}

// Public requests do identical bounded work for known/unknown addresses. SMTP
// and account lookup happen in a single bounded worker, never in the response
// path and never in one unbounded goroutine per anonymous request.
func (s *server) enqueueRecovery(email string) {
	s.mailOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		s.mailCancel = cancel
		s.mailQueue = make(chan string, 64)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case address := <-s.mailQueue:
					job, cancel := context.WithTimeout(ctx, 20*time.Second)
					var uid uuid.UUID
					var actual string
					if err := s.db.QueryRow(job, `SELECT id,email FROM users WHERE lower(email)=lower($1) AND status='active'`, address).Scan(&uid, &actual); err == nil {
						_ = s.sendAccountAction(job, uid, actual, "reset_password")
					}
					cancel()
				}
			}
		}()
	})
	select {
	case s.mailQueue <- email:
	default:
	}
}
func (s *server) requestEmailVerification(w http.ResponseWriter, r *http.Request) {
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	var email string
	var verified bool
	if err := s.db.QueryRow(r.Context(), `SELECT email,email_verified FROM users WHERE id=$1`, uid).Scan(&email, &verified); err != nil {
		write(w, 503, nil)
		return
	}
	if verified {
		write(w, 200, map[string]bool{"verified": true})
		return
	}
	if s.mailer == nil {
		write(w, 503, map[string]string{"error": "email delivery not configured"})
		return
	}
	if err := s.sendAccountAction(r.Context(), uid, email, "verify_email"); err != nil {
		write(w, 429, map[string]string{"error": "try later"})
		return
	}
	write(w, 202, map[string]bool{"accepted": true})
}
func (s *server) consumeAccountAction(w http.ResponseWriter, r *http.Request, purpose string) {
	var in struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Token) != 64 || (purpose == "reset_password" && (len(in.Password) < 8 || len(in.Password) > 1024)) {
		write(w, 400, map[string]string{"error": "invalid or expired action"})
		return
	}
	hash := sha256.Sum256([]byte(in.Token))
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer tx.Rollback(r.Context())
	var uid uuid.UUID
	err = tx.QueryRow(r.Context(), `UPDATE account_action_tokens SET used_at=now() WHERE token_hash=$1 AND purpose=$2 AND used_at IS NULL AND expires_at>now() RETURNING user_id`, hash[:], purpose).Scan(&uid)
	if err != nil {
		write(w, 400, map[string]string{"error": "invalid or expired action"})
		return
	}
	if purpose == "verify_email" {
		if uid != r.Context().Value(userKey{}).(uuid.UUID) {
			write(w, 400, nil)
			return
		}
		_, err = tx.Exec(r.Context(), `UPDATE users SET email_verified=true,updated_at=now() WHERE id=$1`, uid)
	} else {
		var hashed string
		hashed, err = hashPassword(in.Password)
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE users SET password_hash=$2,updated_at=now() WHERE id=$1`, uid, hashed)
		}
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, uid)
		}
		if err == nil {
			_, err = tx.Exec(r.Context(), `UPDATE account_action_tokens SET used_at=now() WHERE user_id=$1 AND purpose='reset_password' AND used_at IS NULL`, uid)
		}
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		write(w, 503, nil)
		return
	}
	w.WriteHeader(204)
}
func (s *server) confirmRecovery(w http.ResponseWriter, r *http.Request) {
	s.consumeAccountAction(w, r, "reset_password")
}
func (s *server) confirmEmail(w http.ResponseWriter, r *http.Request) {
	s.consumeAccountAction(w, r, "verify_email")
}
func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"currentPassword"`
		Next    string `json:"newPassword"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.Next) < 8 || len(in.Next) > 1024 {
		write(w, 400, nil)
		return
	}
	uid := r.Context().Value(userKey{}).(uuid.UUID)
	tx, err := s.db.Begin(r.Context())
	if err != nil {
		write(w, 503, nil)
		return
	}
	defer tx.Rollback(r.Context())
	var old string
	if err = tx.QueryRow(r.Context(), `SELECT password_hash FROM users WHERE id=$1 FOR UPDATE`, uid).Scan(&old); err != nil || !verify(old, in.Current) {
		write(w, 401, nil)
		return
	}
	hashed, err := hashPassword(in.Next)
	if err == nil {
		_, err = tx.Exec(r.Context(), `UPDATE users SET password_hash=$2,updated_at=now() WHERE id=$1`, uid, hashed)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, uid)
	}
	if err == nil {
		_, err = tx.Exec(r.Context(), `UPDATE account_action_tokens SET used_at=now() WHERE user_id=$1 AND purpose='reset_password' AND used_at IS NULL`, uid)
	}
	if err != nil || tx.Commit(r.Context()) != nil {
		write(w, 503, nil)
		return
	}
	w.WriteHeader(204)
}
func (s *server) renameDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || in.Name == "" || len(in.Name) > 100 {
		write(w, 400, nil)
		return
	}
	result, err := s.db.Exec(r.Context(), `UPDATE devices SET name=$3,name_custom=true WHERE id=$1 AND user_id=$2`, id, r.Context().Value(userKey{}), in.Name)
	if err != nil {
		write(w, 503, nil)
		return
	}
	if result.RowsAffected() != 1 {
		write(w, 404, nil)
		return
	}
	w.WriteHeader(204)
}
