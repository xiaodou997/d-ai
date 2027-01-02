package asynctask

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"go.uber.org/zap"
)

var disallowedWebhookPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fec0::/10"),
}

var ErrUnsafeWebhookTarget = errors.New("unsafe webhook target")
var ErrUnsignedWebhook = errors.New("webhook signature metadata is incomplete")

const (
	webhookSignatureHeader  = "X-D-AI-Webhook-Signature"
	webhookTimestampHeader  = "X-D-AI-Webhook-Timestamp"
	webhookDeliveryIDHeader = "X-D-AI-Webhook-ID"
	webhookAttemptHeader    = "X-D-AI-Webhook-Attempt"
	webhookKeyIDHeader      = "X-D-AI-Webhook-Key-ID"
	webhookSignatureVersion = "v1"
	webhookSigningDomain    = "D-AI-WEBHOOK-V1"
)

// WebhookRequest is a fully materialized notification. Payload is sent
// byte-for-byte; callers must not mutate it while Send is running.
type WebhookRequest struct {
	URL        string
	Payload    []byte
	DeliveryID string
	Attempt    int
	Timestamp  int64
	KeyID      string
	Signature  string
}

// WebhookSigner provides detached signatures without coupling the queue to the
// authentication package. Production wires the existing RS256 JWT signer so
// receivers can verify callbacks with the already-published JWKS.
type WebhookSigner interface {
	SignDetached(message []byte) (keyID string, signature []byte, err error)
}

// WebhookSender is the outbound seam. Production uses the guarded HTTPS
// adapter; tests may inject a local adapter without weakening production DNS
// and address checks.
type WebhookSender interface {
	Send(context.Context, WebhookRequest) (statusCode int, err error)
}

type httpWebhookSender struct {
	client *http.Client
}

// NewWebhookSender returns the production HTTPS adapter. DNS resolution and
// dialing are one operation: only the exact, already-vetted IPs are dialed, so
// a hostname cannot pass validation and then rebind to a private address.
func NewWebhookSender() WebhookSender {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DialTLSContext = nil
	transport.TLSHandshakeTimeout = 5 * time.Second
	transport.ResponseHeaderTimeout = 10 * time.Second
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	transport.DialContext = guardedWebhookDialContext(net.DefaultResolver, dialer)
	return newHTTPWebhookSender(&http.Client{Transport: transport})
}

func guardedWebhookDialContext(resolver *net.Resolver, dialer *net.Dialer) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("split webhook address: %w", err)
		}
		var addrs []netip.Addr
		if literal, err := netip.ParseAddr(host); err == nil {
			addrs = []netip.Addr{literal}
		} else {
			addrs, err = resolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, fmt.Errorf("resolve webhook host: %w", err)
			}
		}
		if len(addrs) == 0 {
			return nil, errors.New("webhook host resolved to no addresses")
		}
		for _, addr := range addrs {
			if !isPublicWebhookAddr(addr) {
				return nil, fmt.Errorf("%w: host resolved to %s", ErrUnsafeWebhookTarget, addr)
			}
		}
		var dialErr error
		for _, addr := range addrs {
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(addr.String(), port))
			if err == nil {
				return conn, nil
			}
			dialErr = errors.Join(dialErr, err)
		}
		return nil, fmt.Errorf("dial webhook host: %w", dialErr)
	}
}

func newHTTPWebhookSender(client *http.Client) *httpWebhookSender {
	if client == nil {
		client = &http.Client{}
	}
	cloned := *client
	cloned.Timeout = 10 * time.Second
	cloned.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &httpWebhookSender{client: &cloned}
}

func (s *httpWebhookSender) Send(ctx context.Context, delivery WebhookRequest) (int, error) {
	target, err := normalizeWebhookURL(delivery.URL)
	if err != nil {
		return 0, fmt.Errorf("%w: %v", ErrUnsafeWebhookTarget, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(delivery.Payload))
	if err != nil {
		return 0, fmt.Errorf("build webhook request: %w", err)
	}
	if delivery.DeliveryID == "" || delivery.Attempt < 1 || delivery.Timestamp <= 0 ||
		delivery.KeyID == "" || !strings.HasPrefix(delivery.Signature, webhookSignatureVersion+"=") {
		return 0, ErrUnsignedWebhook
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "D-AI-Webhook/1.0")
	req.Header.Set(webhookSignatureHeader, delivery.Signature)
	req.Header.Set(webhookTimestampHeader, fmt.Sprintf("%d", delivery.Timestamp))
	req.Header.Set(webhookDeliveryIDHeader, delivery.DeliveryID)
	req.Header.Set(webhookAttemptHeader, fmt.Sprintf("%d", delivery.Attempt))
	req.Header.Set(webhookKeyIDHeader, delivery.KeyID)

	resp, err := s.client.Do(req)
	if err != nil {
		return 0, fmt.Errorf("send webhook: %w", err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode, nil
}

func normalizeWebhookURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", errors.New("webhook URL is invalid")
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.Hostname() == "" || u.Opaque != "" {
		return "", errors.New("webhook URL must be an absolute HTTPS URL")
	}
	if u.User != nil {
		return "", errors.New("webhook URL must not contain user information")
	}
	if u.Fragment != "" {
		return "", errors.New("webhook URL must not contain a fragment")
	}
	u.Scheme = "https"
	return u.String(), nil
}

func isPublicWebhookAddr(addr netip.Addr) bool {
	addr = addr.Unmap()
	if !addr.IsValid() || !addr.IsGlobalUnicast() ||
		addr.IsLoopback() ||
		addr.IsPrivate() ||
		addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() ||
		addr.IsMulticast() ||
		addr.IsUnspecified() {
		return false
	}
	for _, prefix := range disallowedWebhookPrefixes {
		if prefix.Contains(addr) {
			return false
		}
	}
	return true
}

func webhookRetryDelay(attempt int) (time.Duration, bool) {
	delays := [...]time.Duration{
		10 * time.Second,
		time.Minute,
		5 * time.Minute,
		30 * time.Minute,
		2 * time.Hour,
	}
	if attempt < 1 || attempt > len(delays) {
		return 0, false
	}
	return delays[attempt-1], true
}

func (e *Engine) webhookWorkerLoop(ctx context.Context) {
	ticker := time.NewTicker(e.cfg.WebhookPollInterval)
	defer ticker.Stop()
	for {
		worked, err := e.claimAndDeliverWebhook(ctx)
		if err != nil && !errors.Is(err, context.Canceled) {
			e.logger.Warn("async task webhook worker: delivery failed", zap.Error(err))
		}
		if worked {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-e.deliveryWake:
		case <-ticker.C:
		}
	}
}

func (e *Engine) claimAndDeliverWebhook(ctx context.Context) (bool, error) {
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	delivery, ok, err := e.store.claimDelivery(ctx, e.workerID, e.cfg.WebhookLeaseTTL)
	if err != nil || !ok {
		return false, err
	}
	e.deliverWebhook(ctx, delivery)
	return true, nil
}

func webhookSigningInput(timestamp int64, deliveryID string, attempt int, payload []byte) []byte {
	prefix := fmt.Sprintf("%s\n%d\n%s\n%d\n", webhookSigningDomain, timestamp, deliveryID, attempt)
	message := make([]byte, 0, len(prefix)+len(payload))
	message = append(message, prefix...)
	return append(message, payload...)
}

func signedWebhookRequest(delivery claimedDelivery, signer WebhookSigner, now time.Time) (WebhookRequest, error) {
	if signer == nil {
		return WebhookRequest{}, errors.New("webhook signer is not configured")
	}
	timestamp := now.UTC().Unix()
	keyID, signature, err := signer.SignDetached(webhookSigningInput(
		timestamp, delivery.ID, delivery.Attempt, delivery.Payload,
	))
	if err != nil {
		return WebhookRequest{}, fmt.Errorf("sign webhook delivery: %w", err)
	}
	if keyID == "" || len(signature) == 0 {
		return WebhookRequest{}, errors.New("webhook signer returned incomplete signature")
	}
	return WebhookRequest{
		URL:        delivery.URL,
		Payload:    delivery.Payload,
		DeliveryID: delivery.ID,
		Attempt:    delivery.Attempt,
		Timestamp:  timestamp,
		KeyID:      keyID,
		Signature:  webhookSignatureVersion + "=" + base64.RawURLEncoding.EncodeToString(signature),
	}, nil
}

func (e *Engine) deliverWebhook(ctx context.Context, delivery claimedDelivery) {
	request, err := signedWebhookRequest(delivery, e.webhookSigner, time.Now())
	statusCode := 0
	if err == nil {
		statusCode, err = e.webhookSender.Send(ctx, request)
	}
	if ctx.Err() != nil {
		return
	}
	e.finishWebhookDelivery(ctx, delivery, classifyWebhookResult(
		delivery.Attempt, delivery.MaxAttempts, statusCode, err,
	))
}

func classifyWebhookResult(attempt, maxAttempts, statusCode int, err error) deliveryOutcome {
	if err == nil && statusCode >= 200 && statusCode < 300 {
		return deliveryOutcome{Status: "delivered", StatusCode: statusCode}
	}
	lastError := ""
	if err != nil {
		lastError = err.Error()
	} else {
		lastError = fmt.Sprintf("webhook returned HTTP %d", statusCode)
	}
	if statusCode == http.StatusGone || errors.Is(err, ErrUnsafeWebhookTarget) {
		return deliveryOutcome{
			Status: "failed", StatusCode: statusCode, LastError: lastError,
		}
	}
	delay, retry := webhookRetryDelay(attempt)
	if attempt >= maxAttempts || !retry {
		return deliveryOutcome{
			Status: "failed", StatusCode: statusCode, LastError: lastError,
		}
	}
	return deliveryOutcome{
		Status: "pending", StatusCode: statusCode, LastError: lastError, RetryAfter: delay,
	}
}

func webhookErrorText(detail string) string {
	const limit = 1024
	if len(detail) > limit {
		detail = detail[:limit]
	}
	// A single-byte replacement cannot exceed the original byte budget.
	return strings.ReplaceAll(strings.ToValidUTF8(detail, "?"), "\x00", "?")
}

func (e *Engine) finishWebhookDelivery(ctx context.Context, delivery claimedDelivery, outcome deliveryOutcome) {
	// Error strings may contain arbitrary bytes. A split rune or NUL makes
	// PostgreSQL reject the entire update and leaves the delivery running.
	outcome.LastError = webhookErrorText(outcome.LastError)
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	written, err := e.store.finishDelivery(writeCtx, delivery.ID, e.workerID, outcome)
	if err != nil {
		e.logger.Warn("async task webhook: writing delivery result failed",
			zap.String("delivery_id", delivery.ID), zap.Error(err))
		return
	}
	if !written {
		return
	}
	if outcome.Status == "pending" {
		e.signalDelivery()
	}
}
