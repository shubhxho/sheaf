package db

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
)

// Exporter writes rows in some format. Call Begin, then Row for each row,
// then End.
type Exporter interface {
	Begin(columns []string, kinds []Kind) error
	Row(Row) error
	End() error
}

// NewExporter returns an exporter for "csv" or "json".
func NewExporter(format string, w io.Writer) Exporter {
	if format == "json" {
		return &jsonExporter{w: bufio.NewWriter(w)}
	}
	return &csvExporter{w: csv.NewWriter(w)}
}

type csvExporter struct {
	w *csv.Writer
}

func (e *csvExporter) Begin(cols []string, _ []Kind) error { return e.w.Write(cols) }
func (e *csvExporter) Row(r Row) error {
	rec := make([]string, len(r))
	for i, v := range r {
		if !v.Null {
			rec[i] = v.Text
		}
	}
	return e.w.Write(rec)
}
func (e *csvExporter) End() error { e.w.Flush(); return e.w.Error() }

type jsonExporter struct {
	w     *bufio.Writer
	cols  []string
	kinds []Kind
	n     int
}

func (e *jsonExporter) Begin(cols []string, kinds []Kind) error {
	e.cols, e.kinds = cols, kinds
	_, err := e.w.WriteString("[")
	return err
}

func (e *jsonExporter) Row(r Row) error {
	if e.n > 0 {
		e.w.WriteString(",")
	}
	e.n++
	e.w.WriteString("\n  ")
	b, err := json.Marshal(RowObject(e.cols, e.kinds, r))
	if err != nil {
		return err
	}
	_, err = e.w.Write(b)
	return err
}

func (e *jsonExporter) End() error {
	if e.n > 0 {
		e.w.WriteString("\n")
	}
	e.w.WriteString("]\n")
	return e.w.Flush()
}

// orderedObject marshals as a JSON object keeping column order.
type orderedObject struct {
	keys []string
	vals []any
}

func (o orderedObject) MarshalJSON() ([]byte, error) {
	buf := []byte{'{'}
	for i, k := range o.keys {
		if i > 0 {
			buf = append(buf, ',')
		}
		kb, _ := json.Marshal(k)
		buf = append(buf, kb...)
		buf = append(buf, ':')
		vb, err := json.Marshal(o.vals[i])
		if err != nil {
			return nil, err
		}
		buf = append(buf, vb...)
	}
	return append(buf, '}'), nil
}

// RowObject turns a row into a JSON-marshalable object with typed values:
// numbers stay numbers, booleans stay booleans and JSON columns are embedded.
func RowObject(cols []string, kinds []Kind, r Row) any {
	o := orderedObject{keys: cols, vals: make([]any, len(cols))}
	for i := range cols {
		k := KindText
		if i < len(kinds) {
			k = kinds[i]
		}
		o.vals[i] = JSONValue(k, r[i])
	}
	return o
}

// JSONValue converts one cell to a typed Go value for JSON.
func JSONValue(k Kind, v Value) any {
	if v.Null {
		return nil
	}
	switch k {
	case KindInt, KindFloat:
		if json.Valid([]byte(v.Text)) {
			if _, err := strconv.ParseFloat(v.Text, 64); err == nil {
				return json.RawMessage(v.Text)
			}
		}
	case KindBool:
		switch v.Text {
		case "true", "t", "1":
			return true
		case "false", "f", "0":
			return false
		}
	case KindJSON:
		if json.Valid([]byte(v.Text)) {
			return json.RawMessage(v.Text)
		}
	}
	return v.Text
}
