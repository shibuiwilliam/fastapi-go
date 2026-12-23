// Package multipart is a limit-enforcing, streaming parser for
// multipart/form-data and application/x-www-form-urlencoded request bodies.
//
// It is the Go counterpart of Starlette's formparsers module (MultiPartParser
// and FormParser, which in turn drive python-multipart) and implements the
// body handling behind FastAPI's Form, File and UploadFile parameters and the
// form_limits setting.
//
// The package is independent of net/http: bodies are read from an io.Reader in
// bounded chunks, honouring a context.Context between reads. Memory use does
// not depend on the body size except where the caller allows it:
//
//   - non-file multipart parts and url-encoded fields are buffered, but each is
//     capped by Limits.MaxPartSize (default 1 MiB);
//   - files are spooled: up to 1 MiB stays in memory, larger files move to an
//     unlinked temporary file (see File);
//   - header blocks are capped at 8 headers of 4224 bytes per part and the
//     boundary at 256 bytes, like python-multipart;
//   - preambles, epilogues and boundary padding are skipped in constant memory.
//
// # Why a hand-written parser
//
// The standard library's mime/multipart was considered and rejected. It buffers
// whole non-file parts without a per-part cap (only a total-memory knob), it
// reports limit violations with its own error text rather than Starlette's
// ("Too many fields. Maximum number of fields is N."), it accepts bare-LF line
// endings (python-multipart rejects them) and applies different boundary-padding
// and header rules than python-multipart. Starlette's observable behaviour (which inputs are 400 and with
// which message) is defined by python-multipart's state machine, so this
// package reproduces that state machine's accept/reject decisions. The
// golden corpus in testdata/golden.json is recorded from the real
// Starlette/python-multipart code (see testdata/gen_golden.py).
//
// # Errors
//
// Violations that Starlette reports as MultiPartException are returned as
// *Error. The HTTP layer maps them to 400 with Error.Message as the detail,
// exactly like Request._get_form. I/O errors from the body reader, temporary
// file errors and context cancellation are returned unchanged (never wrapped
// in *Error).
//
// # Ownership
//
// A successful Parse returns a *Form that owns its files. Call Form.Close to
// release them. On any error, every file created so far is closed before the
// error is returned. Spilled files keep an open descriptor until closed, so a
// form can hold up to max_files descriptors until Form.Close.
package multipart
