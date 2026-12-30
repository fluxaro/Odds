package stats

import (
	"bet-scanner/internal/models"
	"os"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// TeamResolver maps SportyBet team names to external API team names.
type TeamResolver struct {
	aliases map[models.Sport]map[string]string
}

type aliasFile struct {
	Football   map[string]string `yaml:"football"`
	Basketball map[string]string `yaml:"basketball"`
}

// NewTeamResolver loads aliases from yamlPath (optional if empty).
func NewTeamResolver(yamlPath string) (*TeamResolver, error) {
	tr := &TeamResolver{
		aliases: map[models.Sport]map[string]string{
			models.SportFootball:   {},
			models.SportBasketball: {},
		},
	}
	if yamlPath == "" {
		return tr, nil
	}
	raw, err := os.ReadFile(yamlPath)
	if err != nil {
		return nil, err
	}
	var af aliasFile
	if err := yaml.Unmarshal(raw, &af); err != nil {
		return nil, err
	}
	for k, v := range af.Football {
		tr.aliases[models.SportFootball][normalizeTeamKey(k)] = v
	}
	for k, v := range af.Basketball {
		tr.aliases[models.SportBasketball][normalizeTeamKey(k)] = v
	}
	return tr, nil
}

// Resolve maps a SportyBet team name to its canonical external API name.
func (r *TeamResolver) Resolve(sport models.Sport, raw string) string {
	key := normalizeTeamKey(raw)
	if key == "" {
		return ""
	}
	if m, ok := r.aliases[sport]; ok {
		if target, ok := m[key]; ok {
			return target
		}
		// Fuzzy match against alias keys (edit distance <= 2)
		best := ""
		bestDist := 3
		for ak, target := range m {
			if d := levenshtein(key, ak); d < bestDist {
				bestDist = d
				best = target
			}
		}
		if best != "" {
			return best
		}
	}
	return titleCase(key)
}

func normalizeTeamKey(s string) string {
	s = stripAccents(strings.ToLower(strings.TrimSpace(s)))
	replacer := strings.NewReplacer(".", " ", "-", " ", "_", " ")
	s = replacer.Replace(s)
	words := strings.Fields(s)
	var kept []string
	for _, w := range words {
		switch w {
		case "fc", "cf", "sc", "ac", "afc", "club":
			continue
		default:
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

func stripAccents(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case 'á', 'à', 'â', 'ä', 'ã':
			b.WriteRune('a')
		case 'é', 'è', 'ê', 'ë':
			b.WriteRune('e')
		case 'í', 'ì', 'î', 'ï':
			b.WriteRune('i')
		case 'ó', 'ò', 'ô', 'ö', 'õ':
			b.WriteRune('o')
		case 'ú', 'ù', 'û', 'ü':
			b.WriteRune('u')
		case 'ñ':
			b.WriteRune('n')
		case 'ç':
			b.WriteRune('c')
		default:
			if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		rs := []rune(w)
		if len(rs) > 0 {
			rs[0] = unicode.ToUpper(rs[0])
			words[i] = string(rs)
		}
	}
	return strings.Join(words, " ")
}

func levenshtein(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	la, lb := len(ra), len(rb)
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}
