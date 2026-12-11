package compiler

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"reel/pkg/take"
)

type anchorEnv struct {
	prevStartMs int64
	prevEndMs   int64
	hasPrev     bool
	bpm         float64
	take        *take.Bundle
	allTakes    map[string]*take.Bundle
	nodeBounds  map[string][2]int64
}

var (
	reMarker = regexp.MustCompile(`^marker\(\s*["']?([^"')]+)["']?\s*\)$`)
	reBeat   = regexp.MustCompile(`^beat\(\s*([0-9]+(?:\.[0-9]+)?)\s*\)$`)
	reNode   = regexp.MustCompile(`^node\(\s*["']?([^"')]+)["']?\s*\)\.(start|end)$`)
)

// resolveTimeExpr parses logical time expressions such as:
//   - "0ms", "1.5s", "400"
//   - "prev.end - 300ms", "prev.start + 200ms"
//   - "marker(\"share-drawer\") + 200ms", "marker(share-drawer)"
//   - "beat(16)", "beat(8) - 100ms"
//   - "node(\"intro\").end + 150ms"
func resolveTimeExpr(expr string, env anchorEnv) (ms int64, missingMarker string, err error) {
	s := strings.TrimSpace(expr)
	if s == "" {
		if env.hasPrev {
			return env.prevEndMs, "", nil
		}
		return 0, "", nil
	}

	terms, signs, err := splitAdditiveTerms(s)
	if err != nil {
		return 0, "", err
	}

	var total float64
	for i, term := range terms {
		val, miss, err := evalTerm(term, env)
		if err != nil {
			return 0, "", err
		}
		if miss != "" && missingMarker == "" {
			missingMarker = miss
		}
		total += float64(signs[i]) * val
	}
	return int64(math.Round(total)), missingMarker, nil
}

func splitAdditiveTerms(s string) ([]string, []int, error) {
	var terms []string
	var signs []int
	depth := 0
	inQuote := byte(0)
	curSign := 1
	start := 0

	flush := func(end int) error {
		part := strings.TrimSpace(s[start:end])
		if part == "" {
			return fmt.Errorf("empty term in expression %q", s)
		}
		terms = append(terms, part)
		signs = append(signs, curSign)
		return nil
	}

	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == inQuote {
				inQuote = 0
			}
			continue
		}
		switch ch {
		case '"', '\'':
			inQuote = ch
		case '(':
			depth++
		case ')':
			depth--
			if depth < 0 {
				return nil, nil, fmt.Errorf("unbalanced ')' in expression %q", s)
			}
		case '+', '-':
			if depth == 0 {
				if strings.TrimSpace(s[start:i]) == "" {
					if ch == '-' {
						curSign = -curSign
					}
					start = i + 1
					continue
				}
				if err := flush(i); err != nil {
					return nil, nil, err
				}
				if ch == '-' {
					curSign = -1
				} else {
					curSign = 1
				}
				start = i + 1
			}
		}
	}
	if depth != 0 || inQuote != 0 {
		return nil, nil, fmt.Errorf("unbalanced delimiter in expression %q", s)
	}
	if err := flush(len(s)); err != nil {
		return nil, nil, err
	}
	return terms, signs, nil
}

func evalTerm(term string, env anchorEnv) (float64, string, error) {
	switch term {
	case "prev.end":
		return float64(env.prevEndMs), "", nil
	case "prev.start":
		return float64(env.prevStartMs), "", nil
	}

	if m := reMarker.FindStringSubmatch(term); m != nil {
		id := m[1]
		if env.take != nil {
			if mk, ok := env.take.FindMarker(id); ok {
				return float64(mk.TMs), "", nil
			}
		}
		for _, b := range env.allTakes {
			if mk, ok := b.FindMarker(id); ok {
				return float64(mk.TMs), "", nil
			}
		}
		return 0, id, nil
	}

	if m := reBeat.FindStringSubmatch(term); m != nil {
		beatNum, err := strconv.ParseFloat(m[1], 64)
		if err != nil {
			return 0, "", fmt.Errorf("invalid beat %q: %w", term, err)
		}
		bpm := env.bpm
		if bpm <= 0 {
			bpm = 120.0
		}
		msPerBeat := 60000.0 / bpm
		return beatNum * msPerBeat, "", nil
	}

	if m := reNode.FindStringSubmatch(term); m != nil {
		bounds, ok := env.nodeBounds[m[1]]
		if !ok {
			return 0, "", fmt.Errorf("unknown node anchor %q", term)
		}
		if m[2] == "start" {
			return float64(bounds[0]), "", nil
		}
		return float64(bounds[1]), "", nil
	}

	if strings.HasSuffix(term, "ms") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(term, "ms")), 64)
		if err != nil {
			return 0, "", fmt.Errorf("invalid duration %q: %w", term, err)
		}
		return v, "", nil
	}
	if strings.HasSuffix(term, "s") {
		v, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(term, "s")), 64)
		if err != nil {
			return 0, "", fmt.Errorf("invalid duration %q: %w", term, err)
		}
		return v * 1000.0, "", nil
	}
	v, err := strconv.ParseFloat(term, 64)
	if err != nil {
		return 0, "", fmt.Errorf("unrecognized time expression term %q", term)
	}
	return v, "", nil
}
