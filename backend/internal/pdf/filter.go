package pdf

import (
	"bytes"
	"encoding/ascii85"
	"encoding/hex"
	"fmt"
	"io"
)

// ascii85Data undoes ASCII85Decode. The data ends at "~>"; the "<~" that
// other formats open with is allowed.
func ascii85Data(data []byte) ([]byte, error) {
	data = bytes.TrimPrefix(bytes.TrimLeft(data, "\x00\t\n\f\r "), []byte("<~"))
	if i := bytes.IndexByte(data, '~'); i >= 0 {
		data = data[:i] // "~" is not a digit
	}
	out, err := io.ReadAll(io.LimitReader(ascii85.NewDecoder(bytes.NewReader(data)), maxInflated+1))
	if err != nil {
		return nil, err
	}
	if len(out) > maxInflated {
		return nil, errTooBig
	}
	return out, nil
}

// asciiHexData undoes ASCIIHexDecode: pairs of digits with white-space
// anywhere, up to ">". A last digit without a pair is followed by 0.
func asciiHexData(data []byte) ([]byte, error) {
	if i := bytes.IndexByte(data, '>'); i >= 0 {
		data = data[:i]
	}
	digits := make([]byte, 0, len(data)+1)
	for _, c := range data {
		if !isWhite(c) {
			digits = append(digits, c)
		}
	}
	if len(digits)%2 == 1 {
		digits = append(digits, '0')
	}
	out := make([]byte, len(digits)/2)
	if _, err := hex.Decode(out, digits); err != nil {
		return nil, fmt.Errorf("pdf: ASCIIHex data: %w", err)
	}
	return out, nil
}
