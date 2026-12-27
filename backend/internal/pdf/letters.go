package pdf

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The letters a printout can set (ADR-14, REQ-TECH-SYS-009): Windows-1252 with the fonts F1 and F2, and the other letters of the standard
// Helvetica (Latin Extended-A with a few gaps, Ș ș Ț ț) with F3 and F4, the same faces with an encoding of their own (/Differences). A
// document has the two only when it needs them. A letter Helvetica lacks is written with the nearest ones, also a Cyrillic or a Greek one; "?"
// stands only for a sign or a script that has none here.

// cp1252 are the characters of Windows-1252 between 0x80 and 0x9F; 0xA0–0xFF are Latin-1.
var cp1252 = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87, 'ˆ': 0x88, '‰': 0x89, 'Š': 0x8a, '‹': 0x8b, 'Œ': 0x8c, 'Ž': 0x8e,
	'‘': 0x91, '’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97, '˜': 0x98, '™': 0x99, 'š': 0x9a, '›': 0x9b, 'œ': 0x9c, 'ž': 0x9e, 'Ÿ': 0x9f,
}

// extra are the letters of Helvetica outside Windows-1252 with their names and their widths (AFM), in the order of their codes from firstExtra on.
var extra = []struct {
	letter rune
	name   string
	width  int
}{
	{'Ā', "Amacron", 667}, {'ā', "amacron", 556}, {'Ă', "Abreve", 667}, {'ă', "abreve", 556}, {'Ą', "Aogonek", 667}, {'ą', "aogonek", 556},
	{'Ć', "Cacute", 722}, {'ć', "cacute", 500}, {'Č', "Ccaron", 722}, {'č', "ccaron", 500}, {'Ď', "Dcaron", 722}, {'ď', "dcaron", 643},
	{'Đ', "Dcroat", 722}, {'đ', "dcroat", 556}, {'Ē', "Emacron", 667}, {'ē', "emacron", 556}, {'Ė', "Edotaccent", 667}, {'ė', "edotaccent", 556},
	{'Ę', "Eogonek", 667}, {'ę', "eogonek", 556}, {'Ě', "Ecaron", 667}, {'ě', "ecaron", 556}, {'Ğ', "Gbreve", 778}, {'ğ', "gbreve", 556},
	{'Ģ', "Gcommaaccent", 778}, {'ģ', "gcommaaccent", 556}, {'Ī', "Imacron", 278}, {'ī', "imacron", 278}, {'Į', "Iogonek", 278}, {'į', "iogonek", 222},
	{'İ', "Idotaccent", 278}, {'ı', "dotlessi", 278}, {'Ķ', "Kcommaaccent", 667}, {'ķ', "kcommaaccent", 500}, {'Ĺ', "Lacute", 556}, {'ĺ', "lacute", 222},
	{'Ļ', "Lcommaaccent", 556}, {'ļ', "lcommaaccent", 222}, {'Ľ', "Lcaron", 556}, {'ľ', "lcaron", 299}, {'Ł', "Lslash", 556}, {'ł', "lslash", 222},
	{'Ń', "Nacute", 722}, {'ń', "nacute", 556}, {'Ņ', "Ncommaaccent", 722}, {'ņ', "ncommaaccent", 556}, {'Ň', "Ncaron", 722}, {'ň', "ncaron", 556},
	{'Ō', "Omacron", 778}, {'ō', "omacron", 556}, {'Ő', "Ohungarumlaut", 778}, {'ő', "ohungarumlaut", 556}, {'Ŕ', "Racute", 722}, {'ŕ', "racute", 333},
	{'Ŗ', "Rcommaaccent", 722}, {'ŗ', "rcommaaccent", 333}, {'Ř', "Rcaron", 722}, {'ř', "rcaron", 333}, {'Ś', "Sacute", 667}, {'ś', "sacute", 500},
	{'Ş', "Scedilla", 667}, {'ş', "scedilla", 500}, {'Ș', "Scommaaccent", 667}, {'ș', "scommaaccent", 500}, {'Ţ', "Tcommaaccent", 611}, {'ţ', "tcommaaccent", 278},
	{'Ť', "Tcaron", 611}, {'ť', "tcaron", 317}, {'Ū', "Umacron", 722}, {'ū', "umacron", 556}, {'Ů', "Uring", 722}, {'ů', "uring", 556},
	{'Ű', "Uhungarumlaut", 722}, {'ű', "uhungarumlaut", 556}, {'Ų', "Uogonek", 722}, {'ų', "uogonek", 556}, {'Ź', "Zacute", 611}, {'ź', "zacute", 500},
	{'Ż', "Zdotaccent", 611}, {'ż', "zdotaccent", 500},
}

// firstExtra is the code of the first of them; none of the codes is a delimiter of a PDF string.
const firstExtra = 0x80

var extraCode = func() map[rune]byte {
	out := map[rune]byte{}
	for i, x := range extra {
		out[x.letter] = byte(firstExtra + i)
	}
	// Helvetica has one letter for both.
	out['Ț'], out['ț'] = out['Ţ'], out['ţ']
	return out
}()

// marks are the letters that a combining accent makes with the one before it: pairs of the bare and the finished letter. Text from a Mac
// or a copied PDF holds an "é" as two characters.
var marks = map[rune]string{
	0x300: "AÀEÈIÌOÒUÙaàeèiìoòuù",
	0x301: "AÁCĆEÉIÍLĹNŃOÓRŔSŚUÚYÝZŹaácćeéiílĺnńoórŕsśuúyýzź",
	0x302: "AÂEÊIÎOÔUÛaâeêiîoôuû",
	0x303: "AÃNÑOÕaãnñoõ",
	0x304: "AĀEĒIĪOŌUŪaāeēiīoōuū",
	0x306: "AĂGĞaăgğ",
	0x307: "EĖIİZŻeėzż",
	0x308: "AÄEËIÏOÖUÜYŸaäeëiïoöuüyÿ",
	0x30a: "AÅUŮaåuů",
	0x30b: "OŐUŰoőuű",
	0x30c: "CČDĎEĚLĽNŇRŘSŠTŤZŽcčdďeělľnňrřsštťzž",
	0x326: "GĢKĶLĻNŅRŖSȘTȚgģkķlļnņrŗsștț",
	0x327: "CÇGĢKĶLĻNŅRŖSŞTŢcçgģkķlļnņrŗsştţ",
	0x328: "AĄEĘIĮUŲaąeęiįuų",
}

// nearest are what is written for a character that Helvetica lacks.
var nearest = map[rune]string{
	'Ĉ': "C", 'ĉ': "c", 'Ċ': "C", 'ċ': "c", 'Ĕ': "E", 'ĕ': "e", 'Ĝ': "G", 'ĝ': "g", 'Ġ': "G", 'ġ': "g", 'Ĥ': "H", 'ĥ': "h", 'Ħ': "H", 'ħ': "h",
	'Ĩ': "I", 'ĩ': "i", 'Ĭ': "I", 'ĭ': "i", 'Ĳ': "IJ", 'ĳ': "ij", 'Ĵ': "J", 'ĵ': "j", 'ĸ': "k", 'Ŀ': "L", 'ŀ': "l", 'ŉ': "'n", 'Ŋ': "N", 'ŋ': "n",
	'Ŏ': "O", 'ŏ': "o", 'Ŝ': "S", 'ŝ': "s", 'Ŧ': "T", 'ŧ': "t", 'Ũ': "U", 'ũ': "u", 'Ŭ': "U", 'ŭ': "u", 'Ŵ': "W", 'ŵ': "w", 'Ŷ': "Y", 'ŷ': "y", 'ſ': "s",
	'ẞ': "SS", 'Ǆ': "DŽ", 'ǅ': "Dž", 'ǆ': "dž", 'Ǉ': "LJ", 'ǈ': "Lj", 'ǉ': "lj", 'Ǌ': "NJ", 'ǋ': "Nj", 'ǌ': "nj", 'Ǳ': "DZ", 'ǲ': "Dz", 'ǳ': "dz",
	'Ǣ': "Æ", 'ǣ': "æ", 'Ǽ': "Æ", 'ǽ': "æ", 'ə': "e", 'ɛ': "e", 'ɔ': "o", 'ɓ': "b", 'ɗ': "d", 'ɣ': "g", 'ɩ': "i", 'ʹ': "’", 'ʾ': "’", 'ʿ': "‘",
	0x2010: "-", 0x2011: "-", 0x2012: "–", 0x2015: "—", 0x2212: "–", 0x02bc: "’", 0x02bb: "‘", 0x2032: "’", 0x2033: "”", 0x201b: "‘", 0x201f: "“", 0x2024: ".",
	0x2002: " ", 0x2003: " ", 0x2007: " ", 0x2008: " ", 0x2009: " ", 0x200a: " ", 0x202f: " ", 0x205f: " ", 0x2028: " ", 0x2029: " ",
	0x200b: "", 0x200c: "", 0x200d: "", 0x2060: "", 0xfeff: "", 0xfe0e: "", 0xfe0f: "", 0xfb01: "fi", 0xfb02: "fl",
}

// bare are the letters without their marks from a code on: Latin Extended-B, then the block with the Vietnamese ones.
var bare = map[rune]string{
	0x180:  "bBBbBbOCcDDDddEEEFfGGhIIKkllMNnOOoOoPpRSsSstTtTUuUVYyZzZZzz255'w|||!DDdLLlNNnAaIiOoUuUuUuUuUueAaAaAaGgGgKkOoOoZzjDDdGgHWNnAaAaOoAaAaEeEeIiIiOoOoRrRrUuUuSsTtYyHhNdOoZzAaEeOoOoOoOoYylntjdqACcLTsz''BUVEeJjQqRrYy",
	0x1e00: "AaBbBbBbCcDdDdDdDdDdEeEeEeEeEeFfGgHhHhHhHhHhIiIiKkKkKkLlLlLlLlMmMmMmNnNnNnNnOoOoOoOoPpPpRrRrRrRrSsSsSsSsSsTtTtTtTtUuUuUuUuUuVvVvWwWwWwWwWwXxXxYyZzZzZzhtwyasssSdAaAaAaAaAaAaAaAaAaAaAaAaEeEeEeEeEeEeEeEeIiIiOoOoOoOoOoOoOoOoOoOoOoOoUuUuUuUuUuUuUuYyYyYyYyLlVvYy",
}

// scripts are the letters of the Cyrillic and the Greek alphabet, each with how it is written here; a small letter follows from the capital.
var scripts = func() map[rune]string {
	out := map[rune]string{'ς': "s", 'ΐ': "i", 'ΰ': "y"}
	for f := range strings.FieldsSeq(`АA БB ВV ГG ҐG ДD ЂDj ЃG ЕE ЀE ЁE ЄIe ЖZh ЗZ ЅDz ИI ІI ЇI ЙI ЍI ЈJ КK ЌK ЛL ЉLj МM НN ЊNj ОO ПP РR СS ТT ЋC УU ЎU ФF ХKh ЦTs ЧCh
		ЏDz ШSh ЩShch Ъ ЫY Ь ЭE ЮIu ЯIa ΑA ΆA ΒV ΓG ΔD ΕE ΈE ΖZ ΗI ΉI ΘTh ΙI ΊI ΪI ΚK ΛL ΜM ΝN ΞX ΟO ΌO ΠP ΡR ΣS ΤT ΥY ΎY ΫY ΦF ΧCh ΨPs ΩO ΏO`) {
		r, n := utf8.DecodeRuneInString(f)
		out[r], out[unicode.ToLower(r)] = f[n:], strings.ToLower(f[n:])
	}
	return out
}()

// compose puts an accent that stands alone onto the letter before it; one that fits none is left out.
func compose(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x300 && r <= 0x36f }) {
		return s
	}
	var out []rune
	for _, r := range s {
		if r < 0x300 || r > 0x36f {
			out = append(out, r)
			continue
		}
		if len(out) == 0 {
			continue
		}
		pairs := []rune(marks[r])
		for i := 0; i+1 < len(pairs); i += 2 {
			if pairs[i] == out[len(out)-1] {
				out[len(out)-1] = pairs[i+1]
				break
			}
		}
	}
	return string(out)
}

// code is a character in Windows-1252.
func code(r rune) (byte, bool) {
	switch {
	case r < 0x20:
		return ' ', true
	case r < 0x7f, r >= 0xa0 && r <= 0xff:
		return byte(r), true
	}
	c, ok := cp1252[r]
	return c, ok
}

// run is a stretch of a line in one encoding.
type run struct {
	extra bool
	b     []byte
}

// runs encodes a line; one that Windows-1252 holds is a single run.
func runs(s string) []run {
	var out []run
	add := func(extra bool, c byte) {
		if n := len(out); n == 0 || out[n-1].extra != extra {
			out = append(out, run{extra: extra})
		}
		out[len(out)-1].b = append(out[len(out)-1].b, c)
	}
	for _, r := range compose(s) {
		if c, ok := code(r); ok {
			add(false, c)
			continue
		}
		if c, ok := extraCode[r]; ok {
			add(true, c)
			continue
		}
		for _, x := range replacement(r) {
			c, _ := code(x)
			add(false, c)
		}
	}
	return out
}

// replacement is what stands for a character that Helvetica lacks.
func replacement(r rune) string {
	if s, ok := nearest[r]; ok {
		return s
	}
	if s, ok := scripts[r]; ok {
		return s
	}
	for from, letters := range bare {
		if r >= from && int(r-from) < len(letters) {
			return letters[r-from : r-from+1]
		}
	}
	return "?"
}

// Unprintable are the characters of a text for which the PDF writes another letter or "?", each once in their order; a space, a hyphen or a joined "fi" that only
// looks a little different is none.
func Unprintable(s string) []string {
	var out []string
	add := func(x string) {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	var before string
	for _, r := range s {
		if r >= 0x300 && r <= 0x36f {
			if joined := compose(before + string(r)); joined != before {
				before = joined
			} else {
				add(before + string(r))
			}
			continue
		}
		before = string(r)
		_, plain := code(r)
		_, more := extraCode[r]
		_, near := nearest[r]
		if !plain && !more && (!near || unicode.IsLetter(r) && r != 0xfb01 && r != 0xfb02) {
			add(before)
		}
	}
	return out
}

// ligatures are the letters of Helvetica that are no other letter with a mark.
var ligatures = map[rune]string{'ß': "ss", 'Æ': "AE", 'æ': "ae", 'Œ': "OE", 'œ': "oe", 'Ø': "O", 'ø': "o", 'Ł': "L", 'ł': "l", 'Đ': "D", 'đ': "d", 'ı': "i",
	'Ð': "D", 'ð': "d", 'Þ': "Th", 'þ': "th"}

// unmarked are the letters with a mark by their bare letter.
var unmarked = func() map[rune]rune {
	out := map[rune]rune{}
	for _, s := range marks {
		pairs := []rune(s)
		for i := 0; i+1 < len(pairs); i += 2 {
			out[pairs[i+1]] = pairs[i]
		}
	}
	return out
}()

// Plain writes a text with the letters a to z alone, for the name of a file: "Dvořák" is "Dvorak". Signs stay as they are, and a script
// without Latin letters is "?".
func Plain(s string) string {
	var b strings.Builder
	for _, r := range compose(s) {
		text := string(r)
		if x, ok := ligatures[r]; ok {
			text = x
		} else if x, ok := unmarked[r]; ok {
			text = string(x)
		} else if r > 0x7f {
			text = replacement(r)
		}
		b.WriteString(text)
	}
	return b.String()
}

// differences is the encoding of F3 and F4.
func differences() string {
	var b strings.Builder
	b.WriteString("<< /Type /Encoding /BaseEncoding /WinAnsiEncoding /Differences [128")
	for _, x := range extra {
		b.WriteString(" /" + x.name)
	}
	b.WriteString("] >>")
	return b.String()
}

// utf16 is a text as a PDF holds it outside the pages, such as the title.
func utf16(s string) string {
	var b strings.Builder
	b.WriteString("<FEFF")
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		if r > 0xffff {
			r = '?'
		}
		const hex = "0123456789ABCDEF"
		for shift := 12; shift >= 0; shift -= 4 {
			b.WriteByte(hex[r>>shift&15])
		}
	}
	b.WriteString(">")
	return b.String()
}
