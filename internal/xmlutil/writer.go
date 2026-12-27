// Package xmlutil centralizes bounded, escaped XML output.
package xmlutil

import (
	"bytes"
	"encoding/xml"
	"errors"
	"unicode/utf8"
)

// Writer builds one bounded XML document. Construct it with New.
// The zero value is not usable. Do not copy a Writer.
type Writer struct {
	buf   limitedBuffer
	enc   *xml.Encoder
	stack []xml.StartElement
	err   error
}

// ValidText reports whether XML 1.0 can represent the text without replacement.
func ValidText(value string) bool {
	if !utf8.ValidString(value) {
		return false
	}
	for _, char := range value {
		if (char < 0x20 && char != '\t' && char != '\n' && char != '\r') || char == 0xfffe || char == 0xffff {
			return false
		}
	}
	return true
}

// New starts an XML document with a declaration and a maximum size of max bytes.
func New(max int) *Writer {
	w := &Writer{buf: limitedBuffer{max: max}}
	w.enc = xml.NewEncoder(&w.buf)
	w.enc.Indent("", "  ")
	w.token(xml.ProcInst{Target: "xml", Inst: []byte(`version="1.0" encoding="UTF-8"`)})
	return w
}

// Optional writes a text element only for a nonempty value.
func (w *Writer) Optional(name, value string) {
	if value != "" {
		w.Element(name, value)
	}
}

// Element writes one element with escaped text and the supplied attributes.
func (w *Writer) Element(name, value string, attrs ...Attr) {
	w.Start(name, attrs...)
	w.Text(value)
	w.End()
}

// Start opens an element. Pair each call with End.
func (w *Writer) Start(name string, attrs ...Attr) {
	el := xml.StartElement{Name: xml.Name{Local: name}, Attr: attrs}
	w.stack = append(w.stack, el)
	w.token(el)
}

// End closes the most recently opened element.
func (w *Writer) End() {
	if len(w.stack) == 0 {
		w.err = errors.New("unbalanced XML writer")
		return
	}
	i := len(w.stack) - 1
	w.token(w.stack[i].End())
	w.stack = w.stack[:i]
}

// Text writes escaped character data.
func (w *Writer) Text(value string) { w.token(xml.CharData(value)) }

// Directive writes a trusted XML directive without the enclosing delimiters.
func (w *Writer) Directive(value string) { w.token(xml.Directive(value)) }

// Bytes flushes the document and reports unbalanced elements, encoding errors
// or a size limit violation. The returned slice aliases the writer's buffer.
// Copy it before modifying it or writing more data.
func (w *Writer) Bytes() ([]byte, error) {
	if len(w.stack) != 0 {
		return nil, errors.New("unclosed XML elements")
	}
	if w.err != nil {
		return nil, w.err
	}
	if err := w.enc.Flush(); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

func (w *Writer) token(t xml.Token) {
	if w.err == nil {
		w.err = w.enc.EncodeToken(t)
	}
}

// Attr is an XML attribute.
type Attr = xml.Attr

// A builds an attribute with the supplied name and value.
func A(name, value string) Attr { return Attr{Name: xml.Name{Local: name}, Value: value} }

type limitedBuffer struct {
	bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > b.max-b.Len() {
		return 0, errors.New("XML exceeds the configured limit")
	}
	return b.Buffer.Write(p)
}
