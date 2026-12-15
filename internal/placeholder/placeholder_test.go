package placeholder_test

import (
	"reflect"
	"strings"
	"testing"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/placeholder"
)

func TestParsePlainAndWindowsPaths(t *testing.T) {
	input := "Hello world!\nPath: E:\\dev\\tools\\ectx.exe\nSingle {brace} and }end{."
	parsed, err := placeholder.Parse(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(parsed.Refs) != 0 {
		t.Fatalf("expected 0 refs, got %v", parsed.Refs)
	}
	if len(parsed.Tokens) != 1 || parsed.Tokens[0].Kind != placeholder.TokenLiteral || parsed.Tokens[0].Value != input {
		t.Fatalf("unexpected tokens: %+v", parsed.Tokens)
	}
}

func TestParseRefsAndDeduplication(t *testing.T) {
	input := "Header: {{intro}}\nBody: {{ core.rules }} and again {{intro}} + {{git_status-1}}."
	parsed, err := placeholder.Parse(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantRefs := []string{"intro", "core.rules", "git_status-1"}
	if !reflect.DeepEqual(parsed.Refs, wantRefs) {
		t.Fatalf("refs = %v, want %v", parsed.Refs, wantRefs)
	}
	refCount := 0
	for _, tok := range parsed.Tokens {
		if tok.Kind == placeholder.TokenRef {
			refCount++
		}
	}
	if refCount != 4 {
		t.Fatalf("expected 4 TokenRef occurrences, got %d", refCount)
	}
}

func TestParseEscapedPlaceholder(t *testing.T) {
	input := `Literal example: \{{not-a-preset}} and real {{real-preset}} and trailing \`
	parsed, err := placeholder.Parse(input)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantRefs := []string{"real-preset"}
	if !reflect.DeepEqual(parsed.Refs, wantRefs) {
		t.Fatalf("refs = %v, want %v", parsed.Refs, wantRefs)
	}
	var rebuilt strings.Builder
	for _, tok := range parsed.Tokens {
		if tok.Kind == placeholder.TokenLiteral {
			rebuilt.WriteString(tok.Value)
		} else {
			rebuilt.WriteString("<" + tok.Value + ">")
		}
	}
	want := `Literal example: {{not-a-preset}} and real <real-preset> and trailing \`
	if rebuilt.String() != want {
		t.Fatalf("rebuilt = %q, want %q", rebuilt.String(), want)
	}
}

func TestParseSyntaxErrorsFailFast(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		{"unclosed", "prefix {{unclosed"},
		{"empty", "hello {{}} world"},
		{"spaces_only", "hello {{   }} world"},
		{"invalid_slash", "hello {{a/b}} world"},
		{"invalid_space_inside", "hello {{a b}} world"},
		{"newline_inside", "hello {{a\nb}} world"},
		{"leading_dash", "hello {{-bad}} world"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := placeholder.Parse(tc.input)
			if err == nil {
				t.Fatalf("expected syntax error for %q, got nil", tc.input)
			}
			appErr := exitcode.FromError(err)
			if appErr.Code != "PLACEHOLDER_SYNTAX_ERROR" || appErr.ExitCode != exitcode.InvalidArgument {
				t.Fatalf("got code=%s exit=%d, want PLACEHOLDER_SYNTAX_ERROR exit=%d", appErr.Code, appErr.ExitCode, exitcode.InvalidArgument)
			}
		})
	}
}
