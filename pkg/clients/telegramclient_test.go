package clients

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type telegramRoundTripFunc func(*http.Request) (*http.Response, error)

func (f telegramRoundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func telegramResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestTelegramSendPlainText(t *testing.T) {
	const token = "dummy-token"
	const chatID = "-1001234567890123456"
	const text = "Home: Tomorrows bin collections are: Paper & Glass <plain>"
	calls := 0
	client := NewTelegramClient(token, chatID, &http.Client{Transport: telegramRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodPost || req.URL.Scheme != "https" || req.URL.Host != "api.telegram.org" || req.URL.Path != "/bot"+token+"/sendMessage" {
			t.Errorf("unexpected Telegram request method or destination")
		}
		if got := req.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", got)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		fields, err := url.ParseQuery(string(body))
		if err != nil {
			t.Fatal(err)
		}
		if got := fields.Get("chat_id"); got != chatID {
			t.Errorf("chat_id = %q, want %q", got, chatID)
		}
		if got := fields.Get("text"); got != text {
			t.Errorf("text = %q, want %q", got, text)
		}
		if _, ok := fields["parse_mode"]; ok {
			t.Error("parse_mode must be omitted")
		}
		return telegramResponse(http.StatusOK, `{"ok":true,"result":{"message_id":1}}`), nil
	})})

	if err := client.Send(text, false); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if calls != 1 {
		t.Fatalf("requests = %d, want 1", calls)
	}
}

func TestTelegramRejectsHTTPFailureWithoutLeakingBody(t *testing.T) {
	const token = "dummy-secret-token"
	client := NewTelegramClient(token, "12345", &http.Client{Transport: telegramRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return telegramResponse(http.StatusTooManyRequests, `{"ok":false,"description":"secret data dummy-secret-token"}`), nil
	})})
	if err := client.Send("message", false); err == nil {
		t.Fatal("HTTP 429 must fail")
	} else if !strings.Contains(err.Error(), "429") || strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "secret data") {
		t.Fatalf("status error must contain status but not response body or token: %v", err)
	}
}

func TestTelegramRejectsOKFalseEvenOnHTTP200(t *testing.T) {
	client := NewTelegramClient("dummy-token", "12345", &http.Client{Transport: telegramRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return telegramResponse(http.StatusOK, `{"ok":false,"description":"secret detail"}`), nil
	})})
	if err := client.Send("message", false); err == nil {
		t.Fatal("ok:false must fail")
	} else if strings.Contains(err.Error(), "secret detail") {
		t.Fatalf("API description leaked: %v", err)
	}
}

func TestTelegramRejectsMalformedJSON(t *testing.T) {
	client := NewTelegramClient("dummy-token", "12345", &http.Client{Transport: telegramRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return telegramResponse(http.StatusOK, `{"ok":`), nil
	})})
	if err := client.Send("message", false); err == nil {
		t.Fatal("malformed JSON must fail")
	}
}

func TestTelegramNetworkErrorDoesNotLeakToken(t *testing.T) {
	const token = "dummy-secret-token"
	client := NewTelegramClient(token, "12345", &http.Client{Transport: telegramRoundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("network error dummy-secret-token")
	})})
	if err := client.Send("message", false); err == nil {
		t.Fatal("network error must fail")
	} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "/sendMessage") {
		t.Fatalf("network error leaked token or URL: %v", err)
	}
}

func TestTelegramTimeoutDoesNotLeakToken(t *testing.T) {
	const token = "dummy-secret-token"
	client := NewTelegramClient(token, "12345", &http.Client{
		Timeout: 5 * time.Millisecond,
		Transport: telegramRoundTripFunc(func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
	})
	if err := client.Send("message", false); err == nil {
		t.Fatal("timeout must fail")
	} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), "/sendMessage") {
		t.Fatalf("timeout leaked token or URL: %v", err)
	}
}

func TestTelegramRejectsRedirectsWithoutReplayingMessage(t *testing.T) {
	for _, status := range []int{http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, destination := range []string{"https://evil.example/inbox", "http://evil.example/inbox"} {
			for _, customPolicy := range []bool{false, true} {
				name := strconv.Itoa(status) + "/" + destination + "/custom=" + strconv.FormatBool(customPolicy)
				t.Run(name, func(t *testing.T) {
					const token = "dummy-secret-token"
					const message = "private bin reminder"
					calls := 0
					redirectChecks := 0
					httpClient := &http.Client{
						Timeout: 2 * time.Second,
						Transport: telegramRoundTripFunc(func(req *http.Request) (*http.Response, error) {
							calls++
							if calls == 1 {
								resp := telegramResponse(status, "")
								resp.Header.Set("Location", destination)
								return resp, nil
							}
							// A second request would replay the private text to an untrusted host.
							if req.Body != nil {
								body, err := io.ReadAll(req.Body)
								if err != nil {
									t.Fatal(err)
								}
								fields, err := url.ParseQuery(string(body))
								if err != nil {
									t.Fatal(err)
								}
								if fields.Get("text") == message {
									t.Log("private message was replayed in a redirect")
								}
							}
							return telegramResponse(http.StatusOK, `{"ok":true}`), nil
						}),
					}
					if customPolicy {
						httpClient.CheckRedirect = func(*http.Request, []*http.Request) error {
							redirectChecks++
							return nil
						}
					}
					client := NewTelegramClient(token, "12345", httpClient)
					err := client.Send(message, false)
					if calls != 1 {
						t.Errorf("requests = %d, want 1: redirect followed", calls)
					}
					if err == nil {
						t.Error("redirect must fail instead of accepting redirected response")
					} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), destination) {
						t.Errorf("redirect error exposed token or destination: %v", err)
					}
					if redirectChecks != 0 {
						t.Errorf("injected redirect policy invoked %d times, want zero", redirectChecks)
					}
					if httpClient.Timeout != 2*time.Second {
						t.Errorf("injected client timeout changed to %s", httpClient.Timeout)
					}
					if customPolicy && httpClient.CheckRedirect == nil || !customPolicy && httpClient.CheckRedirect != nil {
						t.Error("injected client's redirect policy was modified")
					}
					if customPolicy && httpClient.CheckRedirect != nil {
						if err := httpClient.CheckRedirect(nil, nil); err != nil || redirectChecks != 1 {
							t.Error("injected client's original redirect policy was replaced")
						}
					}
				})
			}
		}
	}
}

func TestTelegramDefaultClientRejectsRedirects(t *testing.T) {
	for _, status := range []int{http.StatusTemporaryRedirect, http.StatusPermanentRedirect} {
		for _, destination := range []string{"https://evil.example/inbox", "http://evil.example/inbox"} {
			t.Run(strconv.Itoa(status)+"/"+destination, func(t *testing.T) {
				const token = "dummy-secret-token"
				client := NewTelegramClient(token, "12345", nil)
				if client.http == nil || client.http.Timeout != telegramTimeout {
					t.Fatal("default client must have a bounded timeout")
				}
				requests := 0
				client.http.Transport = telegramRoundTripFunc(func(req *http.Request) (*http.Response, error) {
					requests++
					if requests == 1 {
						if req.URL.Scheme != "https" || req.URL.Host != "api.telegram.org" {
							t.Error("initial request did not target Telegram over HTTPS")
						}
						resp := telegramResponse(status, "")
						resp.Header.Set("Location", destination)
						return resp, nil
					}
					return telegramResponse(http.StatusOK, `{"ok":true}`), nil
				})
				err := client.Send("private reminder", false)
				if requests != 1 {
					t.Errorf("requests = %d, want 1: default client followed redirect", requests)
				}
				if err == nil || !strings.Contains(err.Error(), strconv.Itoa(status)) {
					t.Errorf("redirect should fail with HTTP status %d, got %v", status, err)
				} else if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), destination) {
					t.Errorf("redirect error leaked token or destination: %v", err)
				}
			})
		}
	}
}

func TestTelegramDryRunMakesNoRequest(t *testing.T) {
	calls := 0
	client := NewTelegramClient("dummy-token", "12345", &http.Client{Transport: telegramRoundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		return telegramResponse(http.StatusOK, `{"ok":true}`), nil
	})})
	if err := client.Send("a reminder", true); err != nil {
		t.Fatalf("dry-run Send: %v", err)
	}
	if calls != 0 {
		t.Fatalf("dry-run made %d requests", calls)
	}
}
