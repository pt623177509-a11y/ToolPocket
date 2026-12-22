package vivaapi

import (
	"bytes"
	"encoding/xml"
	"errors"
	stdimage "image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
)

// makeJSONHighlighter colors one line of JSON. Object keys, string values,
// numbers, keywords and punctuation each use a different color so a response
// with many fields does not turn into one green block.
func makeJSONHighlighter(theme gfx.Theme) highlightFunc {
	keyColor := theme.Info
	stringColor := theme.Success
	numberColor := theme.Warning
	keywordColor := theme.Primary
	punctColor := theme.MutedForeground
	return func(_, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
		n := len(line)
		for i := 0; i < n; {
			c := line[i]
			switch {
			case c == '"':
				j := i + 1
				for j < n {
					if line[j] == '\\' && j+1 < n {
						j += 2
						continue
					}
					if line[j] == '"' {
						j++
						break
					}
					j++
				}
				color := stringColor
				k := j
				for k < n && (line[k] == ' ' || line[k] == '\t') {
					k++
				}
				if k < n && line[k] == ':' {
					color = keyColor
				}
				dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: color})
				i = j
			case c == '-' || (c >= '0' && c <= '9'):
				j := i + 1
				for j < n && isNumberByte(line[j]) {
					j++
				}
				dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: numberColor})
				i = j
			case c == 't' || c == 'f' || c == 'n':
				j := i
				for j < n && line[j] >= 'a' && line[j] <= 'z' {
					j++
				}
				word := line[i:j]
				if word == "true" || word == "false" || word == "null" {
					dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: keywordColor})
				}
				i = j
			case c == '{' || c == '}' || c == '[' || c == ']' || c == ',' || c == ':':
				dst = append(dst, components.CodeEditorRun{Start: i, End: i + 1, Color: punctColor})
				i++
			default:
				i++
			}
		}
		return dst
	}
}

func isNumberByte(c byte) bool {
	return (c >= '0' && c <= '9') || c == '.' || c == 'e' || c == 'E' || c == '+' || c == '-'
}

// makeMarkupHighlighter colors tags, attribute names and attribute values in
// XML and HTML lines.
func makeMarkupHighlighter(theme gfx.Theme) highlightFunc {
	tagColor := theme.Info
	attrColor := theme.Warning
	stringColor := theme.Success
	commentColor := theme.MutedForeground
	return func(_, line string, dst []components.CodeEditorRun) []components.CodeEditorRun {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "<!--") {
			dst = append(dst, components.CodeEditorRun{Start: 0, End: len(line), Color: commentColor, Italic: true})
			return dst
		}
		n := len(line)
		for i := 0; i < n; {
			if line[i] != '<' {
				i++
				continue
			}
			// Comment.
			if strings.HasPrefix(line[i:], "<!--") {
				end := strings.Index(line[i+4:], "-->")
				if end < 0 {
					dst = append(dst, components.CodeEditorRun{Start: i, End: n, Color: commentColor, Italic: true})
					break
				}
				finish := i + 4 + end + 3
				dst = append(dst, components.CodeEditorRun{Start: i, End: finish, Color: commentColor, Italic: true})
				i = finish
				continue
			}
			// Closing angle of the tag.
			tagEnd := strings.IndexByte(line[i:], '>')
			if tagEnd < 0 {
				tagEnd = n - i
			} else {
				tagEnd++
			}
			end := i + tagEnd
			j := i + 1
			if j < n && (line[j] == '/' || line[j] == '!' || line[j] == '?') {
				j++
			}
			nameStart := j
			for j < end && (isTagNameByte(line[j])) {
				j++
			}
			if j > nameStart {
				dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: tagColor})
				i = j
			} else {
				dst = append(dst, components.CodeEditorRun{Start: i, End: i + 1, Color: tagColor})
				i++
			}
			// Attributes inside the tag.
			for i < end {
				c := line[i]
				if c == ' ' || c == '\t' || c == '=' || c == '/' || c == '>' {
					i++
					continue
				}
				if c == '"' || c == '\'' {
					quote := c
					j := i + 1
					for j < end && line[j] != quote {
						j++
					}
					if j < end {
						j++
					}
					dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: stringColor})
					i = j
					continue
				}
				j := i
				for j < end && line[j] != ' ' && line[j] != '\t' && line[j] != '=' && line[j] != '>' && line[j] != '/' {
					j++
				}
				dst = append(dst, components.CodeEditorRun{Start: i, End: j, Color: attrColor})
				i = j
			}
		}
		return dst
	}
}

func isTagNameByte(c byte) bool {
	return c == '-' || c == '_' || c == ':' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

// formatXML re-indents a well-formed XML document. It returns "" when the
// input is not well-formed XML.
func formatXML(raw []byte) string {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	decoder.Strict = true
	var out strings.Builder
	depth := 0
	wrote := false
	indent := func() {
		out.WriteString(strings.Repeat("  ", depth))
	}
	for {
		tok, err := decoder.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if wrote {
				out.WriteByte('\n')
			}
			indent()
			wrote = true
			out.WriteByte('<')
			out.WriteString(t.Name.Local)
			for _, attr := range t.Attr {
				out.WriteByte(' ')
				if attr.Name.Space != "" {
					out.WriteString(attr.Name.Space)
					out.WriteByte(':')
				}
				out.WriteString(attr.Name.Local)
				out.WriteString(`="`)
				out.WriteString(attr.Value)
				out.WriteByte('"')
			}
			out.WriteByte('>')
			depth++
		case xml.EndElement:
			depth--
			if depth < 0 {
				depth = 0
			}
			out.WriteByte('\n')
			indent()
			out.WriteString("</")
			out.WriteString(t.Name.Local)
			out.WriteByte('>')
		case xml.CharData:
			text := strings.TrimSpace(string(t))
			if text != "" {
				out.WriteByte('\n')
				indent()
				out.WriteString(text)
			}
		case xml.Comment:
			if wrote {
				out.WriteByte('\n')
			}
			wrote = true
			indent()
			out.WriteString("<!--")
			out.Write(t)
			out.WriteString("-->")
		case xml.ProcInst:
			if wrote {
				out.WriteByte('\n')
			}
			wrote = true
			out.WriteString("<?")
			out.WriteString(t.Target)
			if len(t.Inst) > 0 {
				out.WriteByte(' ')
				out.Write(t.Inst)
			}
			out.WriteString("?>")
		}
	}
	if out.Len() == 0 {
		return ""
	}
	return out.String()
}

// decodeBitmap decodes PNG/JPEG/GIF response bytes into premultiplied BGRA.
func decodeBitmap(data []byte) (gfx.Bitmap, bool) {
	img, _, err := stdimage.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 || w*h > 40_000_000 {
		return gfx.Bitmap{}, false
	}
	nrgba := stdimage.NewNRGBA(stdimage.Rect(0, 0, w, h))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	pix := make([]byte, w*h*4)
	stride := w * 4
	for y := 0; y < h; y++ {
		srcRow := nrgba.Pix[y*nrgba.Stride:]
		dstRow := pix[y*stride:]
		for x := 0; x < w; x++ {
			r, g, bl, a := srcRow[x*4], srcRow[x*4+1], srcRow[x*4+2], srcRow[x*4+3]
			dstRow[x*4] = uint8((uint16(bl)*uint16(a) + 127) / 255)
			dstRow[x*4+1] = uint8((uint16(g)*uint16(a) + 127) / 255)
			dstRow[x*4+2] = uint8((uint16(r)*uint16(a) + 127) / 255)
			dstRow[x*4+3] = a
		}
	}
	return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: stride, ID: 1, Version: 1}, true
}
