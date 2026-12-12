package records

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

type tTokKind uint8

const (
	tTokEOF tTokKind = iota
	tTokIdent
	tTokString
	tTokInt
	tTokFloat
	tTokTrue
	tTokFalse
	tTokNull
	tTokIn
	tTokNot
	tTokEq
	tTokNeq
	tTokLt
	tTokLte
	tTokGt
	tTokGte
	tTokAnd
	tTokOr
	tTokLParen
	tTokRParen
	tTokLBracket
	tTokRBracket
	tTokComma
	tTokDot
)

type tToken struct {
	kind     tTokKind
	pos      int
	lit      string
	strVal   string
	intVal   int64
	floatVal float64
}

type triageNode interface {
	eval(env map[string]any) any
}

type triageExpr struct{ root triageNode }

func (e triageExpr) eval(env map[string]any) bool {
	if e.root == nil {
		return true
	}
	return triageTruthy(e.root.eval(env))
}

type (
	tLitNode    struct{ val any }
	tListNode   struct{ elems []triageNode }
	tIdentNode  struct{ path []string }
	tUnaryNode  struct{ operand triageNode }
	tBinaryNode struct {
		op          tTokKind
		left, right triageNode
	}
)

func (n tLitNode) eval(_ map[string]any) any { return n.val }

func (n tListNode) eval(env map[string]any) any {
	out := make([]any, len(n.elems))
	for i, e := range n.elems {
		out[i] = e.eval(env)
	}
	return out
}

func (n tIdentNode) eval(env map[string]any) any {
	if env == nil || len(n.path) == 0 {
		return nil
	}
	cur, ok := env[n.path[0]]
	if !ok {
		return nil
	}
	for _, seg := range n.path[1:] {
		if cur == nil {
			return nil
		}
		switch m := cur.(type) {
		case map[string]any:
			cur, ok = m[seg]
		case map[string]string:
			cur, ok = m[seg]
		default:
			rv := reflect.ValueOf(cur)
			if rv.Kind() != reflect.Map || rv.IsNil() || rv.Type().Key().Kind() != reflect.String {
				return nil
			}
			v := rv.MapIndex(reflect.ValueOf(seg).Convert(rv.Type().Key()))
			if !v.IsValid() || !v.CanInterface() {
				return nil
			}
			cur, ok = v.Interface(), true
		}
		if !ok {
			return nil
		}
	}
	return cur
}

func (n tUnaryNode) eval(env map[string]any) any { return !triageTruthy(n.operand.eval(env)) }

func (n tBinaryNode) eval(env map[string]any) any {
	switch n.op {
	case tTokAnd:
		return triageTruthy(n.left.eval(env)) && triageTruthy(n.right.eval(env))
	case tTokOr:
		return triageTruthy(n.left.eval(env)) || triageTruthy(n.right.eval(env))
	case tTokEq:
		return triageEqual(n.left.eval(env), n.right.eval(env))
	case tTokNeq:
		return !triageEqual(n.left.eval(env), n.right.eval(env))
	case tTokLt, tTokLte, tTokGt, tTokGte:
		return triageOrder(n.op, n.left.eval(env), n.right.eval(env))
	case tTokIn:
		return triageIn(n.left.eval(env), n.right.eval(env))
	default:
		return false
	}
}

func parseTriageExpr(src string) (triageExpr, error) {
	tokens, err := tokenizeTriage(src)
	if err != nil {
		return triageExpr{}, err
	}
	if tokens[0].kind == tTokEOF {
		return triageExpr{root: tLitNode{val: true}}, nil
	}
	p := triageParser{tokens: tokens}
	root, err := p.parseOr()
	if err != nil {
		return triageExpr{}, err
	}
	if tok := p.peek(); tok.kind != tTokEOF {
		return triageExpr{}, fmt.Errorf("at offset %d: unexpected token %q", tok.pos, tok.lit)
	}
	return triageExpr{root: root}, nil
}

type triageParser struct {
	tokens []tToken
	pos    int
	depth  int
}

func (p *triageParser) peek() tToken {
	if p.pos >= len(p.tokens) {
		return p.tokens[len(p.tokens)-1]
	}
	return p.tokens[p.pos]
}

func (p *triageParser) next() tToken {
	tok := p.peek()
	if p.pos < len(p.tokens)-1 {
		p.pos++
	}
	return tok
}

func (p *triageParser) parseOr() (triageNode, error) {
	left, err := p.parseAnd()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tTokOr {
		op := p.next().kind
		right, err := p.parseAnd()
		if err != nil {
			return nil, err
		}
		left = tBinaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *triageParser) parseAnd() (triageNode, error) {
	left, err := p.parseEq()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tTokAnd {
		op := p.next().kind
		right, err := p.parseEq()
		if err != nil {
			return nil, err
		}
		left = tBinaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *triageParser) parseEq() (triageNode, error) {
	left, err := p.parseCmp()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tTokEq || p.peek().kind == tTokNeq {
		op := p.next().kind
		right, err := p.parseCmp()
		if err != nil {
			return nil, err
		}
		left = tBinaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *triageParser) parseCmp() (triageNode, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for {
		switch k := p.peek().kind; k {
		case tTokLt, tTokLte, tTokGt, tTokGte, tTokIn:
			p.next()
			right, err := p.parseUnary()
			if err != nil {
				return nil, err
			}
			left = tBinaryNode{op: k, left: left, right: right}
		default:
			return left, nil
		}
	}
}

func (p *triageParser) parseUnary() (triageNode, error) {
	if p.peek().kind == tTokNot {
		p.next()
		p.depth++
		if p.depth > 256 {
			return nil, errors.New("expression nesting too deep")
		}
		op, err := p.parseUnary()
		p.depth--
		if err != nil {
			return nil, err
		}
		return tUnaryNode{operand: op}, nil
	}
	return p.parsePrimary()
}

func (p *triageParser) parsePrimary() (triageNode, error) {
	tok := p.peek()
	switch tok.kind {
	case tTokString:
		p.next()
		return tLitNode{val: tok.strVal}, nil
	case tTokInt:
		p.next()
		return tLitNode{val: tok.intVal}, nil
	case tTokFloat:
		p.next()
		return tLitNode{val: tok.floatVal}, nil
	case tTokTrue:
		p.next()
		return tLitNode{val: true}, nil
	case tTokFalse:
		p.next()
		return tLitNode{val: false}, nil
	case tTokNull:
		p.next()
		return tLitNode{val: nil}, nil
	case tTokIdent:
		p.next()
		path := []string{tok.lit}
		for p.peek().kind == tTokDot {
			p.next()
			seg := p.peek()
			if seg.kind != tTokIdent {
				return nil, fmt.Errorf("at offset %d: expected identifier after '.'", seg.pos)
			}
			p.next()
			path = append(path, seg.lit)
		}
		return tIdentNode{path: path}, nil
	case tTokLParen:
		p.next()
		if p.peek().kind == tTokRParen {
			return nil, fmt.Errorf("at offset %d: empty parentheses", tok.pos)
		}
		p.depth++
		if p.depth > 256 {
			return nil, errors.New("expression nesting too deep")
		}
		inner, err := p.parseOr()
		p.depth--
		if err != nil {
			return nil, err
		}
		if p.peek().kind != tTokRParen {
			return nil, fmt.Errorf("at offset %d: expected ')'", p.peek().pos)
		}
		p.next()
		return inner, nil
	case tTokLBracket:
		p.next()
		if p.peek().kind == tTokRBracket {
			p.next()
			return tListNode{}, nil
		}
		p.depth++
		if p.depth > 256 {
			return nil, errors.New("expression nesting too deep")
		}
		var elems []triageNode
		for {
			elem, err := p.parseOr()
			if err != nil {
				p.depth--
				return nil, err
			}
			elems = append(elems, elem)
			if p.peek().kind == tTokComma {
				p.next()
				if p.peek().kind == tTokRBracket {
					p.depth--
					return nil, errors.New("trailing comma in list literal")
				}
				continue
			}
			if p.peek().kind == tTokRBracket {
				p.next()
				break
			}
			p.depth--
			return nil, fmt.Errorf("at offset %d: expected ',' or ']'", p.peek().pos)
		}
		p.depth--
		return tListNode{elems: elems}, nil
	default:
		return nil, fmt.Errorf("at offset %d: unexpected token %q", tok.pos, tok.lit)
	}
}

func tokenizeTriage(src string) ([]tToken, error) {
	var tokens []tToken
	pos := 0
	for pos < len(src) {
		r, size := utf8.DecodeRuneInString(src[pos:])
		if r == utf8.RuneError && size == 1 {
			return nil, fmt.Errorf("at offset %d: invalid UTF-8", pos)
		}
		if unicode.IsSpace(r) {
			pos += size
			continue
		}
		switch b := src[pos]; b {
		case '(':
			tokens, pos = append(tokens, tToken{kind: tTokLParen, pos: pos, lit: "("}), pos+1
		case ')':
			tokens, pos = append(tokens, tToken{kind: tTokRParen, pos: pos, lit: ")"}), pos+1
		case '[':
			tokens, pos = append(tokens, tToken{kind: tTokLBracket, pos: pos, lit: "["}), pos+1
		case ']':
			tokens, pos = append(tokens, tToken{kind: tTokRBracket, pos: pos, lit: "]"}), pos+1
		case ',':
			tokens, pos = append(tokens, tToken{kind: tTokComma, pos: pos, lit: ","}), pos+1
		case '.':
			tokens, pos = append(tokens, tToken{kind: tTokDot, pos: pos, lit: "."}), pos+1
		case '!':
			if pos+1 < len(src) && src[pos+1] == '=' {
				tokens, pos = append(tokens, tToken{kind: tTokNeq, pos: pos, lit: "!="}), pos+2
			} else {
				tokens, pos = append(tokens, tToken{kind: tTokNot, pos: pos, lit: "!"}), pos+1
			}
		case '=':
			if pos+1 < len(src) && src[pos+1] == '=' {
				tokens, pos = append(tokens, tToken{kind: tTokEq, pos: pos, lit: "=="}), pos+2
			} else {
				return nil, fmt.Errorf("at offset %d: unexpected '=' (use '==')", pos)
			}
		case '<':
			if pos+1 < len(src) && src[pos+1] == '=' {
				tokens, pos = append(tokens, tToken{kind: tTokLte, pos: pos, lit: "<="}), pos+2
			} else {
				tokens, pos = append(tokens, tToken{kind: tTokLt, pos: pos, lit: "<"}), pos+1
			}
		case '>':
			if pos+1 < len(src) && src[pos+1] == '=' {
				tokens, pos = append(tokens, tToken{kind: tTokGte, pos: pos, lit: ">="}), pos+2
			} else {
				tokens, pos = append(tokens, tToken{kind: tTokGt, pos: pos, lit: ">"}), pos+1
			}
		case '&':
			if pos+1 < len(src) && src[pos+1] == '&' {
				tokens, pos = append(tokens, tToken{kind: tTokAnd, pos: pos, lit: "&&"}), pos+2
			} else {
				return nil, fmt.Errorf("at offset %d: unexpected '&' (use '&&')", pos)
			}
		case '|':
			if pos+1 < len(src) && src[pos+1] == '|' {
				tokens, pos = append(tokens, tToken{kind: tTokOr, pos: pos, lit: "||"}), pos+2
			} else {
				return nil, fmt.Errorf("at offset %d: unexpected '|' (use '||')", pos)
			}
		case '"':
			tok, nextPos, err := scanTriageString(src, pos)
			if err != nil {
				return nil, err
			}
			tokens, pos = append(tokens, tok), nextPos
		default:
			if isTriageDigit(b) || (b == '-' && pos+1 < len(src) && isTriageDigit(src[pos+1])) {
				tok, nextPos, err := scanTriageNumber(src, pos)
				if err != nil {
					return nil, err
				}
				tokens, pos = append(tokens, tok), nextPos
			} else if isTriageIdentStart(b) {
				start := pos
				pos++
				for pos < len(src) && (isTriageIdentStart(src[pos]) || isTriageDigit(src[pos])) {
					pos++
				}
				word := src[start:pos]
				kind := tTokIdent
				switch word {
				case "true":
					kind = tTokTrue
				case "false":
					kind = tTokFalse
				case "null":
					kind = tTokNull
				case "in":
					kind = tTokIn
				}
				tokens = append(tokens, tToken{kind: kind, pos: start, lit: word})
			} else {
				return nil, fmt.Errorf("at offset %d: unexpected character %q", pos, r)
			}
		}
	}
	tokens = append(tokens, tToken{kind: tTokEOF, pos: pos})
	return tokens, nil
}

func scanTriageString(src string, start int) (tToken, int, error) {
	pos := start + 1
	var buf strings.Builder
	for pos < len(src) {
		switch b := src[pos]; b {
		case '"':
			return tToken{kind: tTokString, pos: start, lit: src[start : pos+1], strVal: buf.String()}, pos + 1, nil
		case '\\':
			pos++
			if pos >= len(src) {
				return tToken{}, 0, fmt.Errorf("at offset %d: unterminated escape", pos-1)
			}
			switch src[pos] {
			case '"', '\\', '/':
				buf.WriteByte(src[pos])
				pos++
			case 'n':
				buf.WriteByte('\n')
				pos++
			case 't':
				buf.WriteByte('\t')
				pos++
			case 'r':
				buf.WriteByte('\r')
				pos++
			case 'b':
				buf.WriteByte('\b')
				pos++
			case 'f':
				buf.WriteByte('\f')
				pos++
			case 'u':
				if pos+5 > len(src) {
					return tToken{}, 0, fmt.Errorf("at offset %d: invalid \\u escape", pos-1)
				}
				u1, err := strconv.ParseUint(src[pos+1:pos+5], 16, 16)
				if err != nil {
					return tToken{}, 0, fmt.Errorf("at offset %d: invalid \\u escape", pos-1)
				}
				pos += 5
				if 0xD800 <= u1 && u1 <= 0xDBFF {
					if pos+6 > len(src) || src[pos] != '\\' || src[pos+1] != 'u' {
						return tToken{}, 0, errors.New("invalid UTF-16 surrogate pair")
					}
					u2, err := strconv.ParseUint(src[pos+2:pos+6], 16, 16)
					if err != nil || u2 < 0xDC00 || u2 > 0xDFFF {
						return tToken{}, 0, errors.New("invalid UTF-16 surrogate pair")
					}
					pos += 6
					buf.WriteRune(utf16.DecodeRune(rune(u1), rune(u2)))
				} else {
					buf.WriteRune(rune(u1))
				}
			default:
				return tToken{}, 0, fmt.Errorf("at offset %d: invalid escape '\\%c'", pos-1, src[pos])
			}
		case '\n', '\r':
			return tToken{}, 0, fmt.Errorf("at offset %d: unterminated string", start)
		default:
			r, size := utf8.DecodeRuneInString(src[pos:])
			buf.WriteRune(r)
			pos += size
		}
	}
	return tToken{}, 0, fmt.Errorf("at offset %d: unterminated string", start)
}

func scanTriageNumber(src string, start int) (tToken, int, error) {
	pos := start
	if src[pos] == '-' {
		pos++
	}
	for pos < len(src) && isTriageDigit(src[pos]) {
		pos++
	}
	isFloat := false
	if pos < len(src) && src[pos] == '.' {
		isFloat = true
		pos++
		if pos >= len(src) || !isTriageDigit(src[pos]) {
			return tToken{}, 0, fmt.Errorf("at offset %d: invalid float literal", start)
		}
		for pos < len(src) && isTriageDigit(src[pos]) {
			pos++
		}
	}
	if pos < len(src) && (src[pos] == 'e' || src[pos] == 'E') {
		isFloat = true
		pos++
		if pos < len(src) && (src[pos] == '+' || src[pos] == '-') {
			pos++
		}
		if pos >= len(src) || !isTriageDigit(src[pos]) {
			return tToken{}, 0, fmt.Errorf("at offset %d: invalid exponent", start)
		}
		for pos < len(src) && isTriageDigit(src[pos]) {
			pos++
		}
	}
	raw := src[start:pos]
	if isFloat {
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsInf(f, 0) {
			return tToken{}, 0, fmt.Errorf("at offset %d: float out of range", start)
		}
		return tToken{kind: tTokFloat, pos: start, lit: raw, floatVal: f}, pos, nil
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return tToken{}, 0, fmt.Errorf("at offset %d: integer out of range", start)
	}
	return tToken{kind: tTokInt, pos: start, lit: raw, intVal: v}, pos, nil
}

func isTriageDigit(b byte) bool { return '0' <= b && b <= '9' }
func isTriageIdentStart(b byte) bool {
	return ('a' <= b && b <= 'z') || ('A' <= b && b <= 'Z') || b == '_'
}

func triageTruthy(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x != ""
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0 && !math.IsNaN(x)
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Bool:
		return rv.Bool()
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
		return rv.Len() > 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() != 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() != 0
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		return f != 0 && !math.IsNaN(f)
	case reflect.Ptr, reflect.Interface:
		return !rv.IsNil()
	default:
		return true
	}
}

func triageFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case float64:
		return x, !math.IsNaN(x)
	case float32:
		return float64(x), !math.IsNaN(float64(x))
	}
	if v == nil {
		return 0, false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		f := rv.Float()
		return f, !math.IsNaN(f)
	default:
		return 0, false
	}
}

func triageOrder(op tTokKind, lhs, rhs any) bool {
	a, okA := triageFloat(lhs)
	b, okB := triageFloat(rhs)
	if !okA || !okB {
		return false
	}
	switch op {
	case tTokLt:
		return a < b
	case tTokLte:
		return a <= b
	case tTokGt:
		return a > b
	case tTokGte:
		return a >= b
	default:
		return false
	}
}

func triageEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if fa, okA := triageFloat(a); okA {
		fb, okB := triageFloat(b)
		return okB && fa == fb
	}
	if ba, okA := a.(bool); okA {
		bb, okB := b.(bool)
		return okB && ba == bb
	}
	if sa, okA := a.(string); okA {
		sb, okB := b.(string)
		return okB && sa == sb
	}
	return reflect.DeepEqual(a, b)
}

func triageIn(lhs, rhs any) bool {
	if rhs == nil {
		return false
	}
	rv := reflect.ValueOf(rhs)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return false
	}
	for i := range rv.Len() {
		elem := rv.Index(i)
		if elem.CanInterface() && triageEqual(lhs, elem.Interface()) {
			return true
		}
	}
	return false
}
