// Package thetrivia is the library behind the thetrivia command line:
// the HTTP client, request shaping, and the typed data models for
// The Trivia API (the-trivia-api.com).
//
// The Client paces requests, retries transient failures (429 and 5xx),
// and sets an honest User-Agent. All endpoint methods decode JSON into the
// typed Question record.
package thetrivia

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to The Trivia API.
const DefaultUserAgent = "thetrivia/dev (+https://github.com/tamnd/thetrivia-cli)"

// Host is the site this client talks to, claimed by the URI driver in domain.go.
const Host = "the-trivia-api.com"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Config holds runtime configuration for the client.
type Config struct {
	BaseURL string
	Rate    time.Duration
	Retries int
	Timeout time.Duration
}

// DefaultConfig returns sensible, polite defaults for The Trivia API.
func DefaultConfig() Config {
	return Config{
		BaseURL: "https://" + Host,
		Rate:    100 * time.Millisecond,
		Retries: 3,
		Timeout: 15 * time.Second,
	}
}

// Question is one trivia question record, shaped from the API response.
// The ID field carries kit:"id" so a host can mint a thetrivia://id/<id> URI.
type Question struct {
	ID               string   `kit:"id" json:"id"`
	Category         string   `json:"category"`
	Difficulty       string   `json:"difficulty"`
	Question         string   `json:"question"`
	CorrectAnswer    string   `json:"correct_answer"`
	IncorrectAnswers []string `json:"incorrect_answers"`
	IsNiche          bool     `json:"is_niche"`
	Tags             []string `json:"tags"`
}

// wireQuestion is the raw JSON shape returned by the API. The nested
// question.text field is flattened into Question.Question on decode.
type wireQuestion struct {
	ID               string   `json:"id"`
	Category         string   `json:"category"`
	CorrectAnswer    string   `json:"correctAnswer"`
	IncorrectAnswers []string `json:"incorrectAnswers"`
	Question         struct {
		Text string `json:"text"`
	} `json:"question"`
	Difficulty string   `json:"difficulty"`
	IsNiche    bool     `json:"isNiche"`
	Tags       []string `json:"tags"`
}

func (w wireQuestion) toQuestion() Question {
	tags := w.Tags
	if tags == nil {
		tags = []string{}
	}
	incorrect := w.IncorrectAnswers
	if incorrect == nil {
		incorrect = []string{}
	}
	return Question{
		ID:               w.ID,
		Category:         w.Category,
		Difficulty:       w.Difficulty,
		Question:         w.Question.Text,
		CorrectAnswer:    w.CorrectAnswer,
		IncorrectAnswers: incorrect,
		IsNiche:          w.IsNiche,
		Tags:             tags,
	}
}

// Client talks to The Trivia API over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client using DefaultConfig values.
func NewClient() *Client {
	cfg := DefaultConfig()
	return &Client{
		HTTP:      &http.Client{Timeout: cfg.Timeout},
		UserAgent: DefaultUserAgent,
		Rate:      cfg.Rate,
		Retries:   cfg.Retries,
	}
}

// GetQuestions fetches trivia questions from the API.
//
// limit is the number of questions to return (1-50; default 10 when 0).
// categories is a list of category slugs (e.g. "science", "history"); omit to
// get questions from all categories.
// difficulty is one of "easy", "medium", "hard"; omit to get any difficulty.
func (c *Client) GetQuestions(ctx context.Context, limit int, categories []string, difficulty string) ([]Question, error) {
	if limit <= 0 {
		limit = 10
	}

	u, err := url.Parse(BaseURL + "/v2/questions")
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Set("limit", strconv.Itoa(limit))
	if len(categories) > 0 {
		q.Set("categories", strings.Join(categories, ","))
	}
	if difficulty != "" {
		q.Set("difficulty", difficulty)
	}
	u.RawQuery = q.Encode()

	body, err := c.get(ctx, u.String())
	if err != nil {
		return nil, err
	}

	var wire []wireQuestion
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode questions: %w", err)
	}

	out := make([]Question, len(wire))
	for i, w := range wire {
		out[i] = w.toQuestion()
	}
	return out, nil
}

// get fetches a URL with pacing and retries.
func (c *Client) get(ctx context.Context, rawURL string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, rawURL)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", rawURL, lastErr)
}

func (c *Client) do(ctx context.Context, rawURL string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
