package logos

import (
	"bytes"
	"encoding/xml"
	"regexp"
	"strings"
)

var arcNumber = regexp.MustCompile(`^[+-]?(?:[0-9]+\.[0-9]*|\.[0-9]+|[0-9]+)(?:[eE][+-]?[0-9]+)?`)

// spaceSVGArcFlags prepares checked XML for oksvg, which reads the flags and
// coordinates as ordinary floats. Only path data attributes with compact flags
// are rewritten. Certificate verification continues to use the original asset.
func spaceSVGArcFlags(svg []byte) []byte {
	decoder := xml.NewDecoder(bytes.NewReader(svg))
	var out bytes.Buffer
	written := 0
	for {
		start := int(decoder.InputOffset())
		token, err := decoder.Token()
		if err != nil {
			break
		}
		element, ok := token.(xml.StartElement)
		if !ok || element.Name.Local != "path" {
			continue
		}
		for _, attr := range element.Attr {
			if attr.Name.Space != "" || attr.Name.Local != "d" {
				continue
			}
			expanded := spacePathArcFlags(attr.Value)
			if expanded == attr.Value {
				continue
			}
			tag := svg[start:int(decoder.InputOffset())]
			from, to, found := pathDataValue(tag)
			if found {
				out.Write(svg[written : start+from])
				_ = xml.EscapeText(&out, []byte(expanded))
				written = start + to
			}
			break
		}
	}
	if written == 0 {
		return svg
	}
	out.Write(svg[written:])
	return out.Bytes()
}

// pathDataValue locates the bytes of d inside a start tag already checked by
// encoding/xml. This leaves all other XML, including namespace prefixes, alone.
func pathDataValue(tag []byte) (int, int, bool) {
	i := 1
	for i < len(tag) && !svgSpace(tag[i]) && tag[i] != '/' && tag[i] != '>' {
		i++
	}
	for i < len(tag) {
		for i < len(tag) && svgSpace(tag[i]) {
			i++
		}
		name := i
		for i < len(tag) && !svgSpace(tag[i]) && tag[i] != '=' && tag[i] != '/' && tag[i] != '>' {
			i++
		}
		if name == i {
			break
		}
		isData := string(tag[name:i]) == "d"
		for i < len(tag) && svgSpace(tag[i]) {
			i++
		}
		if i == len(tag) || tag[i] != '=' {
			break
		}
		i++
		for i < len(tag) && svgSpace(tag[i]) {
			i++
		}
		if i == len(tag) || (tag[i] != '"' && tag[i] != '\'') {
			break
		}
		end := bytes.IndexByte(tag[i+1:], tag[i])
		if end < 0 {
			break
		}
		if isData {
			return i + 1, i + 1 + end, true
		}
		i += end + 2
	}
	return 0, 0, false
}

func svgSpace(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n'
}

func spacePathArcFlags(path string) string {
	var out strings.Builder
	written := 0
	for i := 0; i < len(path); i++ {
		if path[i] != 'A' && path[i] != 'a' {
			continue
		}
		end := i + 1
		for {
			args, next, compact := readArcArgs(path, end)
			if next == end {
				break
			}
			if compact {
				out.WriteString(path[written:end])
				out.WriteByte(' ')
				out.WriteString(strings.Join(args[:], " "))
				written = next
			}
			end = next
		}
		i = end - 1
	}
	if written == 0 {
		return path
	}
	out.WriteString(path[written:])
	return out.String()
}

func readArcArgs(path string, offset int) (args [7]string, next int, compact bool) {
	i := offset
	for arg := range args {
		before := i
		for i < len(path) && svgSpace(path[i]) {
			i++
		}
		if i < len(path) && path[i] == ',' {
			i++
			for i < len(path) && svgSpace(path[i]) {
				i++
			}
		}
		if i == len(path) {
			return args, offset, false
		}
		start := i
		if arg == 3 || arg == 4 {
			if (arg == 3 && i == before) || (path[i] != '0' && path[i] != '1') {
				return args, offset, false
			}
			i++
		} else {
			number := arcNumber.FindStringIndex(path[i:])
			if number == nil {
				return args, offset, false
			}
			i += number[1]
		}
		compact = compact || ((arg == 4 || arg == 5) && start == before)
		args[arg] = path[start:i]
	}
	return args, i, compact
}
