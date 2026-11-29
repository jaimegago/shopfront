// Package mail sends order confirmation messages over SMTP.
package mail

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

// Confirmation is the content of one order confirmation.
type Confirmation struct {
	OrderID    int64
	To         string
	TotalCents int64
}

// Sender queues confirmations and delivers them in the background, so a slow
// or unreachable mail server never holds up an order.
type Sender struct {
	addr  string
	from  string
	queue chan Confirmation
}

// NewSender returns a sender for host:port with a bounded queue.
func NewSender(host string, port int, from string) *Sender {
	return &Sender{
		addr:  net.JoinHostPort(host, strconv.Itoa(port)),
		from:  from,
		queue: make(chan Confirmation, 256),
	}
}

// Enqueue queues c for delivery, dropping it when the queue is full.
func (s *Sender) Enqueue(c Confirmation) {
	select {
	case s.queue <- c:
	default:
		slog.Warn("confirmation queue full, dropping message", "order_id", c.OrderID)
	}
}

// Run delivers queued confirmations until ctx is done.
func (s *Sender) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case c := <-s.queue:
			if err := s.send(c); err != nil {
				slog.Warn("send order confirmation", "order_id", c.OrderID, "smtp_addr", s.addr, "err", err)
			}
		}
	}
}

func (s *Sender) send(c Confirmation) error {
	conn, err := net.DialTimeout("tcp", s.addr, 5*time.Second)
	if err != nil {
		return err
	}
	host, _, _ := net.SplitHostPort(s.addr)
	cl, err := smtp.NewClient(conn, host)
	if err != nil {
		conn.Close()
		return err
	}
	defer cl.Close()
	if err := cl.Mail(s.from); err != nil {
		return err
	}
	if err := cl.Rcpt(c.To); err != nil {
		return err
	}
	w, err := cl.Data()
	if err != nil {
		return err
	}
	body := strings.Join([]string{
		"From: " + s.from,
		"To: " + c.To,
		fmt.Sprintf("Subject: Your order #%d", c.OrderID),
		"",
		fmt.Sprintf("Thanks for your order. Total: $%d.%02d", c.TotalCents/100, c.TotalCents%100),
		"",
	}, "\r\n")
	if _, err := w.Write([]byte(body)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return cl.Quit()
}
