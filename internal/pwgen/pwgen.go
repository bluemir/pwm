package pwgen

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/binary"

	"github.com/cockroachdb/errors"
)

type Rule struct {
	Length  int      `json:"length,omitempty"`
	Symbols []string `json:"symbols,omitempty"`
}

func DefaultRule() Rule {
	return Rule{
		Length:  20,
		Symbols: []string{"a-z", "A-Z", "0-9", "!@#$%^&*()-_=+"},
	}
}

// ExpandSymbolGroup expands a symbol specification into unique runes.
// Range notation (e.g. "a-z", "A-Z", "0-9") is expanded only when both endpoints
// belong to the same ASCII class (lowercase, uppercase, or digit); all other
// hyphens are treated as literal '-' characters.
func ExpandSymbolGroup(spec string) ([]rune, error) {
	raw := []rune(spec)
	if len(raw) == 0 {
		return nil, errors.New("symbol group is empty")
	}

	seen := make(map[rune]bool, len(raw))
	result := make([]rune, 0, len(raw))
	appendUnique := func(ch rune) {
		if !seen[ch] {
			seen[ch] = true
			result = append(result, ch)
		}
	}

	for i := 0; i < len(raw); i++ {
		if i+2 < len(raw) && raw[i+1] == '-' && isValidRange(raw[i], raw[i+2]) {
			for ch := raw[i]; ch <= raw[i+2]; ch++ {
				appendUnique(ch)
			}
			i += 2
			continue
		}
		appendUnique(raw[i])
	}

	return result, nil
}

func isValidRange(start, end rune) bool {
	if start > end {
		return false
	}
	switch {
	case start >= 'a' && end <= 'z':
		return true
	case start >= 'A' && end <= 'Z':
		return true
	case start >= '0' && end <= '9':
		return true
	default:
		return false
	}
}

// Generate deterministically derives a password from masterKey, salt, and rule
// using HMAC-SHA512. Every symbol group in rule.Symbols is guaranteed to appear
// at least once in the generated password.
func Generate(masterKey, salt string, rule Rule) (string, error) {
	if rule.Length <= 0 {
		return "", errors.Errorf("password length must be positive, got %d", rule.Length)
	}
	if len(rule.Symbols) == 0 {
		return "", errors.New("symbols rule must contain at least one group")
	}

	groups := make([][]rune, len(rule.Symbols))
	combinedSeen := make(map[rune]bool)
	combined := make([]rune, 0)

	for i, spec := range rule.Symbols {
		expanded, err := ExpandSymbolGroup(spec)
		if err != nil {
			return "", errors.Wrapf(err, "invalid symbol group %q", spec)
		}
		groups[i] = expanded
		for _, ch := range expanded {
			if !combinedSeen[ch] {
				combinedSeen[ch] = true
				combined = append(combined, ch)
			}
		}
	}

	if rule.Length < len(groups) {
		return "", errors.Errorf("password length %d is smaller than symbol group count %d", rule.Length, len(groups))
	}

	stream := newHMACStream([]byte(masterKey), []byte(salt))
	chars := make([]rune, 0, rule.Length)

	for _, group := range groups {
		chars = append(chars, group[stream.nextInt(len(group))])
	}
	for len(chars) < rule.Length {
		chars = append(chars, combined[stream.nextInt(len(combined))])
	}

	// Fisher-Yates shuffle using the same deterministic stream.
	for i := len(chars) - 1; i > 0; i-- {
		j := stream.nextInt(i + 1)
		chars[i], chars[j] = chars[j], chars[i]
	}

	return string(chars), nil
}

type hmacStream struct {
	key     []byte
	salt    []byte
	counter uint32
	buf     []byte
	pos     int
}

func newHMACStream(key, salt []byte) *hmacStream {
	return &hmacStream{
		key:  key,
		salt: salt,
	}
}

func (s *hmacStream) refill() {
	mac := hmac.New(sha512.New, s.key)
	mac.Write(s.salt)
	if s.counter > 0 {
		var counterBytes [4]byte
		binary.BigEndian.PutUint32(counterBytes[:], s.counter)
		mac.Write([]byte{0})
		mac.Write(counterBytes[:])
	}
	s.buf = mac.Sum(s.buf[:0])
	s.pos = 0
	s.counter++
}

func (s *hmacStream) nextByte() byte {
	if s.pos >= len(s.buf) {
		s.refill()
	}
	b := s.buf[s.pos]
	s.pos++
	return b
}

func (s *hmacStream) nextUint32() uint32 {
	var raw [4]byte
	for i := range raw {
		raw[i] = s.nextByte()
	}
	return binary.BigEndian.Uint32(raw[:])
}

// nextInt returns an unbiased deterministic integer in [0, bound).
func (s *hmacStream) nextInt(bound int) int {
	if bound <= 1 {
		return 0
	}
	if bound <= 256 {
		limit := 256 - (256 % bound)
		for {
			val := int(s.nextByte())
			if val < limit {
				return val % bound
			}
		}
	}
	boundU32 := uint32(bound)
	limit := ^uint32(0) - (^uint32(0) % boundU32)
	for {
		val := s.nextUint32()
		if val < limit {
			return int(val % boundU32)
		}
	}
}
