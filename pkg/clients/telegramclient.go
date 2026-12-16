package clients

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	telegramTimeout          = 10 * time.Second
	telegramMaxResponseBytes = 16 << 10
)

// TelegramClient sends plain-text notifications to one Telegram chat.
type TelegramClient struct {
	token  string
	chatID string
	http   *http.Client
}

// NewTelegramClient accepts a custom HTTP client for testing; nil uses the default transport.
func NewTelegramClient(token, chatID string, httpClient *http.Client) *TelegramClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: telegramTimeout}
	}
	// Clone so an injected client's redirect policy and timeout remain untouched.
	client := *httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	return &TelegramClient{token: token, chatID: chatID, http: &client}
}

// Send posts one message, or only logs its intended destination and text in dry-run mode.
func (c *TelegramClient) Send(text string, dryRun bool) error {
	if dryRun {
		log.Printf("DRY RUN: Would send Telegram message to chat %s: %s", c.chatID, text)
		return nil
	}

	fields := url.Values{"chat_id": {c.chatID}, "text": {text}}
	ctx, cancel := context.WithTimeout(context.Background(), telegramTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		"https://api.telegram.org/bot"+c.token+"/sendMessage", strings.NewReader(fields.Encode()))
	if err != nil {
		// net/http wraps errors with the request URL, which contains the bot token.
		return fmt.Errorf("Telegram request creation failed")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return fmt.Errorf("Telegram API returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, telegramMaxResponseBytes+1))
	if err != nil || len(body) > telegramMaxResponseBytes {
		return fmt.Errorf("Telegram response could not be read")
	}
	var result struct {
		OK bool `json:"ok"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return fmt.Errorf("Telegram response is invalid JSON")
	}
	if !result.OK {
		return fmt.Errorf("Telegram API rejected the message")
	}
	return nil
}
