package vocabulary

import (
	"bytes"
	"encoding/json"
)

// inOrder encodes fitted, which is the encoded document decoded with some
// tokens taken out, with its keys in the order encoded has them: a decoded
// object forgets the order, and the builders declare one.
func inOrder(encoded []byte, fitted map[string]any) ([]byte, error) {
	in := json.NewDecoder(bytes.NewReader(encoded))
	in.UseNumber()
	w := &orderedWriter{in: in}
	if err := w.value(fitted); err != nil {
		return nil, err
	}
	return append(w.out, '\n'), nil
}

// orderedWriter copies a decoded value out, reading the encoded one beside
// it for the order.
type orderedWriter struct {
	in  *json.Decoder
	out []byte
}

// value writes held, whose encoding is the next value of the input.
func (w *orderedWriter) value(held any) error {
	switch v := held.(type) {
	case map[string]any:
		return w.object(v)
	case []any:
		return w.list(v)
	}
	if _, err := w.in.Token(); err != nil {
		return err
	}
	return w.plain(held)
}

// object writes the keys fields still holds, as the input comes to them.
func (w *orderedWriter) object(fields map[string]any) error {
	if _, err := w.in.Token(); err != nil {
		return err
	}
	w.out = append(w.out, '{')
	first := true
	for w.in.More() {
		token, err := w.in.Token()
		if err != nil {
			return err
		}
		key, _ := token.(string)
		held, kept := fields[key]
		if !kept {
			if err := w.skip(); err != nil {
				return err
			}
			continue
		}
		if !first {
			w.out = append(w.out, ',')
		}
		first = false
		if err := w.plain(key); err != nil {
			return err
		}
		w.out = append(w.out, ':')
		if key == "promoTypes" {
			// The one list that can be shorter than the input's.
			if err := w.skip(); err != nil {
				return err
			}
			err = w.plain(held)
		} else {
			err = w.value(held)
		}
		if err != nil {
			return err
		}
	}
	w.out = append(w.out, '}')
	_, err := w.in.Token()
	return err
}

func (w *orderedWriter) list(items []any) error {
	if _, err := w.in.Token(); err != nil {
		return err
	}
	w.out = append(w.out, '[')
	for i, item := range items {
		if i > 0 {
			w.out = append(w.out, ',')
		}
		if err := w.value(item); err != nil {
			return err
		}
	}
	w.out = append(w.out, ']')
	_, err := w.in.Token()
	return err
}

// skip reads past the input's next value.
func (w *orderedWriter) skip() error {
	var past any
	return w.in.Decode(&past)
}

// plain writes a value as it encodes on its own.
func (w *orderedWriter) plain(held any) error {
	encoded, err := json.Marshal(held)
	if err != nil {
		return err
	}
	w.out = append(w.out, encoded...)
	return nil
}
