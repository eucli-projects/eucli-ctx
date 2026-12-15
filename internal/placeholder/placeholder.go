package placeholder

import (
	"fmt"
	"strings"

	"eucli-ctx/internal/exitcode"
	"eucli-ctx/internal/model"
)

// TokenKind differentiates literal text segments from preset placeholder references.
type TokenKind int

const (
	TokenLiteral TokenKind = iota
	TokenRef
)

// Token is one lexical unit produced by scanning a text preset body.
type Token struct {
	Kind   TokenKind
	Value  string
	Offset int
	Line   int
	Col    int
}

// Parsed is the linear scan result of a text preset body.
type Parsed struct {
	Tokens []Token
	Refs   []string
}

// Parse linearly scans input into literal segments and preset placeholder tokens.
//
// Grammar:
//   - `\{{` produces a literal `{{` without initiating a placeholder (any `\` not
//     immediately followed by `{{` stays literal so Windows paths need no escaping).
//   - `{{<id>}}` references preset `<id>` (outer ASCII spaces/tabs trimmed; newlines
//     and invalid IDs fail fast with PLACEHOLDER_SYNTAX_ERROR).
//   - An unclosed `{{` fails fast with PLACEHOLDER_SYNTAX_ERROR.
func Parse(input string) (Parsed, error) {
	var (
		tokens  []Token
		refs    []string
		seenRef = make(map[string]struct{})
		litBuf  strings.Builder
		litOff  = 0
		litLine = 1
		litCol  = 1
		line    = 1
		col     = 1
	)

	flushLiteral := func() {
		if litBuf.Len() == 0 {
			return
		}
		tokens = append(tokens, Token{
			Kind:   TokenLiteral,
			Value:  litBuf.String(),
			Offset: litOff,
			Line:   litLine,
			Col:    litCol,
		})
		litBuf.Reset()
	}

	appendLiteral := func(s string, off, ln, cl int) {
		if litBuf.Len() == 0 {
			litOff = off
			litLine = ln
			litCol = cl
		}
		litBuf.WriteString(s)
	}

	n := len(input)
	for i := 0; i < n; {
		// Escaped literal `\{{` -> `{{`.
		if input[i] == '\\' && i+2 < n && input[i+1] == '{' && input[i+2] == '{' {
			appendLiteral("{{", i, line, col)
			i += 3
			col += 3
			continue
		}

		// Placeholder opening `{{`.
		if i+1 < n && input[i] == '{' && input[i+1] == '{' {
			startOff, startLine, startCol := i, line, col
			closeRel := strings.Index(input[i+2:], "}}")
			if closeRel < 0 {
				return Parsed{}, exitcode.New(
					exitcode.InvalidArgument,
					"PLACEHOLDER_SYNTAX_ERROR",
					fmt.Sprintf("第 %d 行第 %d 列存在未闭合占位符 '{{'", startLine, startCol),
				).WithDetail("line", startLine).WithDetail("col", startCol)
			}
			rawInner := input[i+2 : i+2+closeRel]
			if strings.ContainsAny(rawInner, "\r\n") {
				return Parsed{}, exitcode.New(
					exitcode.InvalidArgument,
					"PLACEHOLDER_SYNTAX_ERROR",
					fmt.Sprintf("第 %d 行第 %d 列占位符不允许跨行", startLine, startCol),
				).WithDetail("line", startLine).WithDetail("col", startCol)
			}
			id := strings.Trim(rawInner, " \t")
			if id == "" {
				return Parsed{}, exitcode.New(
					exitcode.InvalidArgument,
					"PLACEHOLDER_SYNTAX_ERROR",
					fmt.Sprintf("第 %d 行第 %d 列存在空占位符 '{{}}'", startLine, startCol),
				).WithDetail("line", startLine).WithDetail("col", startCol)
			}
			if err := model.ValidateID(id); err != nil {
				return Parsed{}, exitcode.New(
					exitcode.InvalidArgument,
					"PLACEHOLDER_SYNTAX_ERROR",
					fmt.Sprintf("第 %d 行第 %d 列占位符 %q 非法：%v", startLine, startCol, rawInner, err),
				).WithDetail("line", startLine).WithDetail("col", startCol).WithDetail("raw", rawInner)
			}

			flushLiteral()
			tokens = append(tokens, Token{
				Kind:   TokenRef,
				Value:  id,
				Offset: startOff,
				Line:   startLine,
				Col:    startCol,
			})
			if _, exists := seenRef[id]; !exists {
				seenRef[id] = struct{}{}
				refs = append(refs, id)
			}

			advance := 2 + closeRel + 2
			i += advance
			col += advance
			continue
		}

		// Plain byte/rune advance (ASCII delimiters allow byte-wise check while preserving UTF-8 verbatim).
		ch := input[i]
		appendLiteral(input[i:i+1], i, line, col)
		i++
		if ch == '\n' {
			line++
			col = 1
		} else {
			col++
		}
	}

	flushLiteral()
	return Parsed{Tokens: tokens, Refs: refs}, nil
}

// ExtractRefs returns deduplicated referenced preset IDs in appearance order.
func ExtractRefs(input string) ([]string, error) {
	parsed, err := Parse(input)
	if err != nil {
		return nil, err
	}
	return parsed.Refs, nil
}
