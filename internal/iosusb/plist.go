package iosusb

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Only the XML property lists of usbmuxd and lockdownd are needed: dictionaries
// of strings, integers, booleans and arrays.

// EncodePlist writes a dictionary whose values are strings, ints, bools,
// arrays or further dictionaries.
func EncodePlist(value map[string]any) []byte {
	var out bytes.Buffer
	out.WriteString(xml.Header + `<plist version="1.0">`)
	encodeValue(&out, value)
	out.WriteString("</plist>")
	return out.Bytes()
}

func encodeValue(out *bytes.Buffer, value any) {
	text := func(tag, content string) {
		out.WriteString("<" + tag + ">")
		_ = xml.EscapeText(out, []byte(content))
		out.WriteString("</" + tag + ">")
	}
	switch value := value.(type) {
	case map[string]any:
		out.WriteString("<dict>")
		for key, item := range value {
			text("key", key)
			encodeValue(out, item)
		}
		out.WriteString("</dict>")
	case []any:
		out.WriteString("<array>")
		for _, item := range value {
			encodeValue(out, item)
		}
		out.WriteString("</array>")
	case int:
		text("integer", strconv.Itoa(value))
	case bool:
		out.WriteString("<" + strconv.FormatBool(value) + "/>")
	default:
		text("string", fmt.Sprint(value))
	}
}

// DecodePlist reads the dictionary at the root of an XML property list.
func DecodePlist(data []byte) (map[string]any, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("plist: %w", err)
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local != "plist" {
			value, err := decodeValue(decoder, start, 0)
			if err != nil {
				return nil, fmt.Errorf("plist: %w", err)
			}
			if root, ok := value.(map[string]any); ok {
				return root, nil
			}
			return nil, errors.New("plist: root is not a dictionary")
		}
	}
}

func decodeValue(decoder *xml.Decoder, start xml.StartElement, depth int) (any, error) {
	if depth > 32 {
		return nil, errors.New("nested too deeply")
	}
	switch start.Name.Local {
	case "dict", "array":
		dict, array, key := map[string]any{}, []any{}, ""
		for {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			switch token := token.(type) {
			case xml.EndElement:
				if start.Name.Local == "dict" {
					return dict, nil
				}
				return array, nil
			case xml.StartElement:
				if token.Name.Local == "key" {
					if err := decoder.DecodeElement(&key, &token); err != nil {
						return nil, err
					}
					continue
				}
				value, err := decodeValue(decoder, token, depth+1)
				if err != nil {
					return nil, err
				}
				dict[key] = value
				array = append(array, value)
			}
		}
	case "true", "false":
		return start.Name.Local == "true", decoder.Skip()
	}
	var text string
	if err := decoder.DecodeElement(&text, &start); err != nil {
		return nil, err
	}
	if start.Name.Local == "integer" {
		// Some identifiers do not fit; none of them is needed.
		number, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return text, nil
		}
		return number, nil
	}
	return text, nil
}

// readLimited reads one message body of a trusted-looking size.
func readLimited(r io.Reader, size uint32) ([]byte, error) {
	if size > 4<<20 {
		return nil, fmt.Errorf("message of %d bytes", size)
	}
	body := make([]byte, size)
	_, err := io.ReadFull(r, body)
	return body, err
}
