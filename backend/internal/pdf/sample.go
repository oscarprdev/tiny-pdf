package pdf

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"sort"
	"strings"
)

func streamObj(dict, content string) string {
	return fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(content), content)
}

// Sample returns a one-page fillable form for trying the app. With
// compressed=true it uses an object stream and a predicted xref stream,
// which exercises the PDF 1.5 code paths in tests.
func Sample(compressed bool) []byte {
	page := strings.Join([]string{
		"BT /Helv 22 Tf 72 730 Td (Tiny PDF sample form) Tj ET",
		"BT /Helv 11 Tf 72 686 Td (Full name) Tj ET",
		"BT /Helv 11 Tf 72 651 Td (Email) Tj ET",
		"BT /Helv 11 Tf 72 616 Td (Notes) Tj ET",
		"BT /Helv 11 Tf 72 529 Td (Newsletter) Tj ET",
		"BT /Helv 11 Tf 72 494 Td (Plan) Tj ET",
		"BT /Helv 11 Tf 172 494 Td (Basic) Tj ET",
		"BT /Helv 11 Tf 252 494 Td (Pro) Tj ET",
		"BT /Helv 11 Tf 72 456 Td (Country) Tj ET",
		"0.7 G 0.8 w",
		"150 680 300 20 re S 150 645 300 20 re S 150 560 300 70 re S",
		"150 525 16 16 re S 150 490 16 16 re S 230 490 16 16 re S 150 450 150 20 re S",
	}, "\n")
	check := "q 0 g BT /ZaDb 12 Tf 2.2 3.2 Td (4) Tj ET Q"
	dot := "q 0 g BT /ZaDb 10 Tf 3.1 4.1 Td (l) Tj ET Q"
	zadb := "/Resources << /Font << /ZaDb 16 0 R >> >> /BBox [0 0 16 16] /Subtype /Form"

	objs := map[int]string{
		1:  "<< /Type /Catalog /Pages 2 0 R /AcroForm << /Fields [5 0 R 6 0 R 7 0 R 8 0 R 9 0 R 12 0 R] /DR << /Font << /Helv 13 0 R /ZaDb 16 0 R >> >> /DA (/Helv 0 Tf 0 g) /NeedAppearances true >> >>",
		2:  "<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		3:  "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents 4 0 R /Resources << /Font << /Helv 13 0 R >> >> /Annots [5 0 R 6 0 R 7 0 R 8 0 R 10 0 R 11 0 R 12 0 R] >>",
		4:  streamObj("", page),
		5:  "<< /Type /Annot /Subtype /Widget /FT /Tx /T (name) /V (Ada Lovelace) /Rect [150 680 450 700] /P 3 0 R /F 4 /DA (/Helv 12 Tf 0 g) >>",
		6:  "<< /Type /Annot /Subtype /Widget /FT /Tx /T (email) /V () /Rect [150 645 450 665] /P 3 0 R /F 4 /DA (/Helv 12 Tf 0 g) >>",
		7:  "<< /Type /Annot /Subtype /Widget /FT /Tx /Ff 4096 /T (notes) /V (Edit me on the right \\(and watch the PDF\\)) /Rect [150 560 450 630] /P 3 0 R /F 4 /DA (/Helv 10 Tf 0 g) >>",
		8:  "<< /Type /Annot /Subtype /Widget /FT /Btn /T (newsletter) /V /Off /AS /Off /Rect [150 525 166 541] /P 3 0 R /F 4 /MK << /CA (4) >> /AP << /N << /Yes 14 0 R /Off 15 0 R >> >> >>",
		9:  "<< /FT /Btn /Ff 49152 /T (plan) /V /basic /Kids [10 0 R 11 0 R] >>",
		10: "<< /Type /Annot /Subtype /Widget /Parent 9 0 R /Rect [150 490 166 506] /P 3 0 R /F 4 /AS /basic /MK << /CA (l) >> /AP << /N << /basic 17 0 R /Off 15 0 R >> >> >>",
		11: "<< /Type /Annot /Subtype /Widget /Parent 9 0 R /Rect [230 490 246 506] /P 3 0 R /F 4 /AS /Off /MK << /CA (l) >> /AP << /N << /pro 17 0 R /Off 15 0 R >> >> >>",
		12: "<< /Type /Annot /Subtype /Widget /FT /Ch /Ff 131072 /T (country) /V (Spain) /Opt [(Spain) (France) (Portugal) (Italy)] /Rect [150 450 300 470] /P 3 0 R /F 4 /DA (/Helv 12 Tf 0 g) >>",
		13: "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		14: streamObj(zadb, check),
		15: streamObj("/BBox [0 0 16 16] /Subtype /Form", ""),
		16: "<< /Type /Font /Subtype /Type1 /BaseFont /ZapfDingbats >>",
		17: streamObj(zadb, dot),
	}
	n := len(objs)

	var b bytes.Buffer
	b.WriteString("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, n+3)
	var packed []int
	for i := 1; i <= n; i++ {
		if compressed && !strings.Contains(objs[i], "stream") {
			packed = append(packed, i)
			continue
		}
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i, objs[i])
	}
	if !compressed {
		xref := b.Len()
		fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f\r\n", n+1)
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "%010d 00000 n\r\n", offsets[i])
		}
		fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", n+1, xref)
		return b.Bytes()
	}

	stm, xnum := n+1, n+2
	sort.Ints(packed)
	index := map[int]int{}
	var hdr, body bytes.Buffer
	for i, num := range packed {
		index[num] = i
		fmt.Fprintf(&hdr, "%d %d ", num, body.Len())
		body.WriteString(objs[num] + "\n")
	}
	z := deflate(append(hdr.Bytes(), body.Bytes()...))
	offsets[stm] = b.Len()
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /ObjStm /N %d /First %d /Filter /FlateDecode /Length %d >>\nstream\n", stm, len(packed), hdr.Len(), len(z))
	b.Write(z)
	b.WriteString("\nendstream\nendobj\n")

	offsets[xnum] = b.Len()
	var rows []byte
	prev := make([]byte, 7)
	for i := 0; i <= xnum; i++ {
		var row []byte
		if idx, ok := index[i]; ok {
			row = []byte{2, 0, 0, byte(stm >> 8), byte(stm), byte(idx >> 8), byte(idx)}
		} else if i == 0 {
			row = []byte{0, 0, 0, 0, 0, 0xff, 0xff}
		} else {
			o := offsets[i]
			row = []byte{1, byte(o >> 24), byte(o >> 16), byte(o >> 8), byte(o), 0, 0}
		}
		rows = append(rows, 2) // PNG "Up" predictor
		for j := range row {
			rows = append(rows, row[j]-prev[j])
		}
		prev = row
	}
	z = deflate(rows)
	fmt.Fprintf(&b, "%d 0 obj\n<< /Type /XRef /Size %d /W [1 4 2] /Root 1 0 R /Filter /FlateDecode /DecodeParms << /Predictor 12 /Columns 7 >> /Length %d >>\nstream\n", xnum, xnum+1, len(z))
	b.Write(z)
	fmt.Fprintf(&b, "\nendstream\nendobj\nstartxref\n%d\n%%%%EOF\n", offsets[xnum])
	return b.Bytes()
}

func deflate(data []byte) []byte {
	var b bytes.Buffer
	w := zlib.NewWriter(&b)
	w.Write(data)
	w.Close()
	return b.Bytes()
}
