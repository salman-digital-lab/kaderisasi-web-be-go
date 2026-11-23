package pdfcheck

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"testing"
)

// A small object stream that inflates past the budget is refused without
// being held in memory.
func TestRefusesOversizedObjectStream(t *testing.T) {
	var packed bytes.Buffer
	w := zlib.NewWriter(&packed)
	chunk := make([]byte, 1<<20)
	for range (maxInflated >> 20) + 1 {
		_, _ = w.Write(chunk)
	}
	_ = w.Close()
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.7\n")
	fmt.Fprintf(&pdf, "1 0 obj\n<< /Type /ObjStm /N 1 /First 4 /Filter /FlateDecode /Length %d >>\nstream\n", packed.Len())
	pdf.Write(packed.Bytes())
	pdf.WriteString("\nendstream\nendobj\n")
	pdf.WriteString("2 0 obj\n<< /Type /Catalog /Pages 3 0 R >>\nendobj\n")
	pdf.WriteString("3 0 obj\n<< /Type /Pages /Kids [4 0 R] /Count 1 >>\nendobj\n")
	pdf.WriteString("4 0 obj\n<< /Type /Page /Parent 3 0 R >>\nendobj\n")
	pdf.WriteString("trailer\n<< /Root 2 0 R >>\n")
	if HasPages(pdf.Bytes()) {
		t.Fatal("a document with an oversized object stream was accepted")
	}
}

// Object headers that share one distant terminator would each be searched in
// full; the document is refused once that work exceeds the scan budget.
func TestRefusesHeadersSharingOneTerminator(t *testing.T) {
	data := append([]byte("%PDF-1.7\n"), bytes.Repeat([]byte("1 0 obj "), 1<<17)...)
	data = append(data, "endobj\n"...)
	if !parse(data).broken {
		t.Fatal("overlapping objects were parsed in full")
	}
}
