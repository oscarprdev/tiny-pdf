package pdf

import (
	"bytes"
	"encoding/ascii85"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
)

// ascii85Data undoes ASCII85Decode. The data ends at "~>"; the "<~" that
// other formats open with is allowed.
func ascii85Data(data []byte) ([]byte, error) {
	const white = "\x00\t\n\f\r "
	data = bytes.TrimPrefix(bytes.TrimLeft(data, white), []byte("<~"))
	if i := bytes.IndexByte(data, '~'); i >= 0 {
		// "~" is not a digit: it can only open the end marker.
		if rest := bytes.TrimLeft(data[i+1:], white); len(rest) > 0 && rest[0] != '>' {
			return nil, errors.New("pdf: ASCII85 data: \"~\" without \">\"")
		}
		data = data[:i]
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
