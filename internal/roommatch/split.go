package roommatch

import (
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// token is one word in lower case without accents, or a mark: "." ends a
// sentence, "," separates inside one, "|" offers a choice.
type token struct {
	word   string
	plural bool // the word lost an "s"
}

func newToken(word string) token {
	// "suites" and "suite" are one word. Phrases in the lexicon go through the
	// same cut, so it need not be good grammar, only the same everywhere.
	if len(word) > 3 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") {
		return token{word[:len(word)-1], true}
	}
	return token{word, false}
}

// plainLetters are for letters that Unicode does not take apart into a plain letter and an accent.
var plainLetters = strings.NewReplacer("ß", "ss", "ø", "o", "Ø", "O", "æ", "ae", "ł", "l", "Ł", "L", " w/", " with ")

func split(s string) []token {
	runes := []rune(norm.NFKD.String(plainLetters.Replace(s)))
	at := func(i int) rune {
		if i < 0 || i >= len(runes) {
			return ' '
		}
		return runes[i]
	}
	var out []token
	var word strings.Builder
	flush := func() {
		if word.Len() > 0 {
			out = append(out, newToken(word.String()))
			word.Reset()
		}
	}
	mark := func(m string) { flush(); out = append(out, token{word: m}) }
	for i, r := range runes {
		betweenDigits := unicode.IsDigit(at(i-1)) && unicode.IsDigit(at(i+1))
		switch {
		case r >= 0x300 && r <= 0x36f: // an accent, now apart from its letter
		case unicode.IsLetter(r) || unicode.IsMark(r):
			if unicode.IsDigit(at(i - 1)) { // "20m2" is a number and a unit
				flush()
			}
			word.WriteRune(unicode.ToLower(r))
		case unicode.IsNumber(r), (r == '.' || r == ',') && betweenDigits:
			word.WriteRune(r)
		case r == '\'' || r == '’':
			if at(i+1) != 's' || unicode.IsLetter(at(i+2)) { // "l'atelier" is two words, "john's" one
				flush()
			}
		case (r == '-' || r == '–') && (betweenDigits || at(i-1) == ' ' && at(i+1) == ' ' && unicode.IsDigit(at(i-2)) && unicode.IsDigit(at(i+2))):
			flush()
			out = append(out, token{word: "to"})
		case r == '|' || r == '/':
			mark("|")
		case r == '&' || r == '+':
			flush()
			out = append(out, token{word: "and"})
		case r == '.':
			// "sq. ft." and "approx. 30" go on; a new sentence starts with a capital.
			if next := at(i + 1); unicode.IsSpace(next) && !unicode.IsLower(at(i+2)) && word.String() != "sq" {
				mark(".")
			} else {
				flush()
			}
		case strings.ContainsRune("!?;\n•", r):
			mark(".")
		case unicode.IsPunct(r) && r != '-' && r != '–' && r != ':': // a colon joins a label and its value
			mark(",")
		default:
			flush()
		}
	}
	flush()
	return out
}

// hit is one phrase of an offer with what the lexicon says about it.
type hit struct {
	entry
	word   string
	words  int // how many words the phrase has
	plural bool
	n      int     // for a number that counts something
	size   float64 // for any number
	used   bool    // a fact was read from it
	mood   mood
}

// sentences looks every phrase up, the longest first.
func sentences(s string) [][]hit {
	tokens := split(s)
	var out [][]hit
	var line []hit
	for i := 0; i < len(tokens); {
		if tokens[i].word == "." {
			out, line, i = append(out, line), nil, i+1
			continue
		}
		h := look(tokens[i:])
		line = append(line, h)
		i += h.words
	}
	return append(out, line)
}

func look(tokens []token) hit {
	first := tokens[0]
	switch first.word {
	case ",":
		return hit{entry: entry{class: stop}, word: ",", words: 1}
	case "|":
		return hit{entry: entry{class: or}, word: "|", words: 1}
	}
	h := longestPhrase(tokens)
	if h.words > 1 && kindFollows(h, tokens) {
		h = longestPhrase(tokens[:1])
	}
	if h.class == number {
		h.n, _ = strconv.Atoi(h.value)
		h.size = float64(h.n)
	} else if size, ok := parseNumber(first.word); ok && h.class == unknown {
		h.class, h.size = number, size
		if size == float64(int(size)) {
			h.n = int(size)
		}
	}
	return h
}

// longestPhrase finds the longest phrase of the lexicon that tokens start
// with, or else gives the first word as unknown.
func longestPhrase(tokens []token) hit {
	for n := min(longest, len(tokens)); n > 0; n-- {
		phrase, plural := tokens[0].word, tokens[0].plural
		for _, t := range tokens[1:n] {
			phrase += " " + t.word
			plural = plural || t.plural
		}
		if e, ok := phrases[phrase]; ok {
			return hit{entry: e, word: phrase, words: n, plural: plural}
		}
	}
	return hit{word: tokens[0].word, words: 1}
}

// kindFollows reports whether h is a phrase like "dos camas", a twin room when
// it stands alone, and the words after it name the bed: "dos camas dobles".
// Then the number, the bed and its kind are read one by one.
func kindFollows(h hit, tokens []token) bool {
	if h.class != bedKind || strings.Contains(h.value, " ") || h.words == len(tokens) ||
		phrases[tokens[h.words-1].word].class != bedWord {
		return false
	}
	// The kind may be a phrase that starts at the bed: "camas individuales".
	return longestPhrase(tokens[h.words-1:]).class == bedKind || longestPhrase(tokens[h.words:]).class == bedKind
}

// parseNumber reads "1,044" and "1.044" as thousands and "22.1" and "22,1" as
// fractions, by the number of digits that follow.
func parseNumber(s string) (float64, bool) {
	if i := strings.LastIndexAny(s, ".,"); i >= 0 {
		whole := strings.NewReplacer(".", "", ",", "").Replace(s[:i])
		if s = whole + s[i+1:]; len(s)-len(whole) != 3 {
			s = whole + "." + s[len(whole):]
		}
	}
	n, err := strconv.ParseFloat(s, 64)
	return n, err == nil && n < 1e6
}
