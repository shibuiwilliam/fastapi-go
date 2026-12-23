package multipart

import (
	"bytes"
	"fmt"
)

type qsState uint8

const (
	qsBeforeField qsState = iota
	qsName
	qsValue
)

// qsParser is a streaming application/x-www-form-urlencoded parser with the
// semantics of python-multipart's QuerystringParser (non-strict) plus
// Starlette's FormParser limits:
//
//   - fields are separated by '&'; empty fields ("&&", leading/trailing '&')
//     are skipped;
//   - the name ends at the first '='; a field without '=' has an empty value;
//   - name and value bytes of one field count together against max_part_size,
//     checked as bytes arrive;
//   - the field count is checked when a field ends.
type qsParser struct {
	cfg    *config
	state  qsState
	name   []byte
	value  []byte
	size   int
	fields int
	items  []Item
}

func newQSParser(cfg *config) *qsParser { return &qsParser{cfg: cfg} }

func (p *qsParser) startField() {
	p.size = 0
	p.name = p.name[:0]
	p.value = p.value[:0]
}

func (p *qsParser) add(dst *[]byte, b []byte) error {
	if len(b) == 0 {
		return nil
	}
	p.size += len(b)
	if m := p.cfg.limits.MaxPartSize; m >= 0 && p.size > m {
		return &Error{Message: fmt.Sprintf("Field exceeded maximum size of %dKB.", m/1024)}
	}
	*dst = append(*dst, b...)
	return nil
}

func (p *qsParser) endField() error {
	p.fields++
	if m := p.cfg.limits.MaxFields; m >= 0 && p.fields > m {
		return &Error{Message: fmt.Sprintf("Too many fields. Maximum number of fields is %d.", m)}
	}
	p.items = append(p.items, Item{Name: unquotePlus(p.name), Value: unquotePlus(p.value)})
	return nil
}

func (p *qsParser) write(data []byte) error {
	for i := 0; i < len(data); {
		switch p.state {
		case qsBeforeField:
			if data[i] == '&' {
				i++
				continue
			}
			p.startField()
			p.state = qsName
		case qsName:
			rest := data[i:]
			amp := bytes.IndexByte(rest, '&')
			scan := rest
			if amp >= 0 {
				scan = rest[:amp]
			}
			if eq := bytes.IndexByte(scan, '='); eq >= 0 {
				if err := p.add(&p.name, rest[:eq]); err != nil {
					return err
				}
				i += eq + 1
				p.state = qsValue
			} else if amp >= 0 {
				if err := p.add(&p.name, rest[:amp]); err != nil {
					return err
				}
				if err := p.endField(); err != nil {
					return err
				}
				i += amp + 1
				p.state = qsBeforeField
			} else {
				if err := p.add(&p.name, rest); err != nil {
					return err
				}
				i = len(data)
			}
		case qsValue:
			rest := data[i:]
			if amp := bytes.IndexByte(rest, '&'); amp >= 0 {
				if err := p.add(&p.value, rest[:amp]); err != nil {
					return err
				}
				if err := p.endField(); err != nil {
					return err
				}
				i += amp + 1
				p.state = qsBeforeField
			} else {
				if err := p.add(&p.value, rest); err != nil {
					return err
				}
				i = len(data)
			}
		}
	}
	return nil
}

func (p *qsParser) finish() error {
	if p.state != qsBeforeField {
		return p.endField()
	}
	return nil
}
