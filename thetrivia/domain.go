package thetrivia

import (
	"context"
	"strings"
	"unicode"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes The Trivia API as a kit Domain: a driver that a multi-domain
// host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/thetrivia-cli/thetrivia"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host dereferences
// thetrivia:// URIs by routing to the operations Register installs. The same
// Domain also builds the standalone thetrivia binary (see cli.NewApp), so the
// binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the thetrivia driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against, and
// the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "thetrivia",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "thetrivia",
			Short:  "A command line for The Trivia API.",
			Long: `A command line for The Trivia API.

thetrivia reads public question data from the-trivia-api.com over plain HTTPS,
shapes it into clean records, and prints output that pipes into the rest of
your tools. No API key, nothing to run alongside it.`,
			Site: Host,
			Repo: "https://github.com/tamnd/thetrivia-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{
		Name:    "questions",
		Group:   "read",
		Summary: "Fetch trivia questions",
	}, getQuestions)

	kit.Handle(app, kit.OpMeta{
		Name:    "random",
		Group:   "read",
		Single:  true,
		Summary: "Fetch a single random trivia question",
	}, getRandom)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type questionsInput struct {
	Limit      int     `kit:"flag,inherit" help:"number of questions" default:"10"`
	Categories string  `kit:"flag" help:"comma-separated categories (e.g. science,history)"`
	Difficulty string  `kit:"flag" help:"difficulty: easy, medium, hard"`
	Client     *Client `kit:"inject"`
}

type randomInput struct {
	Difficulty string  `kit:"flag" help:"difficulty: easy, medium, hard"`
	Client     *Client `kit:"inject"`
}

// --- handlers ---

func getQuestions(ctx context.Context, in questionsInput, emit func(Question) error) error {
	cats := splitCategories(in.Categories)
	questions, err := in.Client.GetQuestions(ctx, in.Limit, cats, in.Difficulty)
	if err != nil {
		return err
	}
	for _, q := range questions {
		if err := emit(q); err != nil {
			return err
		}
	}
	return nil
}

func getRandom(ctx context.Context, in randomInput, emit func(Question) error) error {
	questions, err := in.Client.GetQuestions(ctx, 1, nil, in.Difficulty)
	if err != nil {
		return err
	}
	for _, q := range questions {
		if err := emit(q); err != nil {
			return err
		}
	}
	return nil
}

// --- Resolver ---

// Classify turns any accepted input into the canonical (type, id).
// A numeric string (bare question id) becomes ("id", input).
// Anything else becomes ("query", input), treated as a search term.
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	if input == "" {
		return "", "", errs.Usage("thetrivia: empty input")
	}
	if isNumeric(input) {
		return "id", input, nil
	}
	return "query", input, nil
}

// Locate returns the live URL for a (type, id) pair.
// For "id", that is the question endpoint on the-trivia-api.com.
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "id":
		return "https://" + Host + "/v2/questions/" + id, nil
	default:
		return "", errs.Usage("thetrivia has no resource type %q", uriType)
	}
}

// --- helpers ---

// splitCategories splits a comma-separated category string into a slice,
// trimming whitespace and dropping empty strings.
func splitCategories(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	out := parts[:0]
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// isNumeric reports whether s consists entirely of ASCII digits (question IDs
// from The Trivia API are MongoDB ObjectIDs, which are 24-char hex strings).
// We treat a string as an id if it is all hex digits and 24 chars long,
// which is the ObjectID format used by the-trivia-api.com.
func isNumeric(s string) bool {
	if len(s) != 24 {
		return false
	}
	for _, r := range s {
		if !unicode.Is(unicode.ASCII_Hex_Digit, r) {
			return false
		}
	}
	return true
}
