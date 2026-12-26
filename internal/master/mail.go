package master

import (
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

type MailConfig struct {
	Host     string
	Port     int
	Mode     string // "starttls" or "tls"
	User     string
	Password string
	From     string
}

func (s *Store) MailConfig() (MailConfig, error) {
	var c MailConfig
	b := s.Setting("mail")
	if b == nil {
		return c, nil
	}
	plain, err := s.Open(b)
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(plain), &c)
}

func (s *Store) SetMailConfig(c MailConfig) error {
	b, _ := json.Marshal(c)
	return s.SetSetting("mail", s.Seal(string(b)))
}

// sendMail only talks to the server over TLS. There is no plaintext fallback.
func sendMail(c MailConfig, to, subject, text string) error {
	if c.Host == "" {
		return errors.New("Der E-Mail-Versand ist noch nicht eingerichtet")
	}
	from, err := mail.ParseAddress(c.From)
	if err != nil {
		return fmt.Errorf("Absender ungültig: %w", err)
	}
	rcpt, err := mail.ParseAddress(to)
	if err != nil {
		return fmt.Errorf("Empfänger ungültig: %w", err)
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	tlsCfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	d := &net.Dialer{Timeout: 15 * time.Second}
	var conn net.Conn
	if c.Mode == "tls" {
		conn, err = tls.DialWithDialer(d, "tcp", addr, tlsCfg)
	} else {
		conn, err = d.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(30 * time.Second))
	cl, err := smtp.NewClient(conn, c.Host)
	if err != nil {
		return err
	}
	if c.Mode != "tls" {
		if err := cl.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("STARTTLS: %w", err)
		}
	}
	if c.User != "" {
		if err := cl.Auth(smtp.PlainAuth("", c.User, c.Password, c.Host)); err != nil {
			return fmt.Errorf("Anmeldung am Mailserver: %w", err)
		}
	}
	if err := cl.Mail(from.Address); err != nil {
		return err
	}
	if err := cl.Rcpt(rcpt.Address); err != nil {
		return err
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	msg := strings.Join([]string{
		"From: " + from.String(), "To: " + rcpt.String(),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + time.Now().Format(time.RFC1123Z),
		"MIME-Version: 1.0", "Content-Type: text/plain; charset=utf-8", "Content-Transfer-Encoding: 8bit",
		"", strings.ReplaceAll(text, "\n", "\r\n"),
	}, "\r\n")
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
