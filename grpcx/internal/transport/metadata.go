package transport

import (
	"fmt"
	"net/http"
	"strings"

	"google.golang.org/grpc/metadata"
)

const binSuffix = "-bin"

// IsReserved reports whether k (lower case) is a header that gRPC itself uses, so that it is
// neither handed to the application as metadata nor accepted from it (grpc-go's
// isReservedHeader).
func IsReserved(k string) bool {
	if k != "" && k[0] == ':' {
		return true
	}
	switch k {
	case "content-type", "user-agent", "grpc-message-type", "grpc-encoding", "grpc-message",
		"grpc-status", "grpc-timeout", "te":
		return true
	}
	return false
}

// isHopByHop reports whether k (lower case) is a header that belongs to one HTTP connection
// (RFC 9110 section 7.6.1). It is not metadata of a call, and a response header that names one
// would change the framing of an HTTP/1.1 response.
func isHopByHop(k string) bool {
	switch k {
	case "connection", "keep-alive", "proxy-authenticate", "proxy-authorization", "proxy-connection",
		"trailer", "transfer-encoding", "upgrade":
		return true
	}
	return false
}

// droppedOnTheWire reports whether the application may not send k (lower case) as response
// metadata: what gRPC reserves, what the status writes itself, and the headers of HTTP
// framing and of the connection.
func droppedOnTheWire(k string) bool {
	return IsReserved(k) || k == "grpc-status-details-bin" || k == "content-length" || isHopByHop(k)
}

// connectionTokens are the header names that the Connection header of r lists: they are
// hop-by-hop for this request too (RFC 9110 section 7.6.1), so a header that a proxy in front
// listed there (Connection: x-user) is not passed on as metadata.
func connectionTokens(r *http.Request) map[string]bool {
	var m map[string]bool
	for _, v := range r.Header["Connection"] {
		for _, tok := range strings.Split(v, ",") {
			if tok = strings.ToLower(strings.TrimSpace(tok)); tok != "" {
				if m == nil {
					m = map[string]bool{}
				}
				m[tok] = true
			}
		}
	}
	return m
}

// MetadataFromRequest returns the incoming metadata of r, the way grpc-go's ServeHTTP builds it:
// the headers with lower-case keys except the reserved ones, plus content-type, :authority (the
// Host) and user-agent. "-bin" values are decoded from base64; a value that is not is an error.
func MetadataFromRequest(r *http.Request) (metadata.MD, error) {
	md := make(metadata.MD, len(r.Header)+2)
	md["content-type"] = []string{r.Header.Get("Content-Type")}
	if r.Host != "" {
		md[":authority"] = []string{r.Host}
	}
	hop := connectionTokens(r)
	for k, vv := range r.Header {
		k = strings.ToLower(k)
		if (IsReserved(k) && k != "user-agent") || isHopByHop(k) || hop[k] {
			continue
		}
		bin := strings.HasSuffix(k, binSuffix)
		for _, v := range vv {
			if bin {
				b, err := DecodeBinHeader(v)
				if err != nil {
					return nil, fmt.Errorf("malformed binary metadata %q in header %q: %v", v, k, err)
				}
				v = string(b)
			}
			md[k] = append(md[k], v)
		}
	}
	return md, nil
}

// AddMetadata adds md to h as headers, with prefix before every key (http.TrailerPrefix sends
// them as trailers that were not declared). Reserved keys and the headers of HTTP framing and
// of the connection are dropped, "-bin" values are encoded as base64.
func AddMetadata(h http.Header, md metadata.MD, prefix string) {
	for k, vv := range md {
		if droppedOnTheWire(k) {
			continue
		}
		bin := strings.HasSuffix(k, binSuffix)
		key := prefix + http.CanonicalHeaderKey(k)
		for _, v := range vv {
			if bin {
				v = EncodeBinHeader([]byte(v))
			}
			h.Add(key, v)
		}
	}
}

// ValidateMetadata checks outgoing metadata the way grpc-go does: keys are made of [0-9a-z-_.]
// and the values of non-binary keys are printable ASCII.
func ValidateMetadata(md metadata.MD) error {
	for k, vv := range md {
		if k == "" {
			return fmt.Errorf("there is an empty key in the header")
		}
		for i := 0; i < len(k); i++ {
			c := k[i]
			if (c < '0' || c > '9') && (c < 'a' || c > 'z') && c != '-' && c != '_' && c != '.' {
				return fmt.Errorf("header key %q contains illegal characters not in [0-9a-z-_.]", k)
			}
		}
		if strings.HasSuffix(k, binSuffix) {
			continue
		}
		for _, v := range vv {
			for i := 0; i < len(v); i++ {
				if v[i] < ' ' || v[i] > '~' {
					return fmt.Errorf("header key %q contains value with non-printable ASCII characters", k)
				}
			}
		}
	}
	return nil
}
