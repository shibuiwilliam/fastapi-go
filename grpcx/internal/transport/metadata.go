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

// MetadataFromRequest returns the incoming metadata of r, the way grpc-go's ServeHTTP builds it:
// the headers with lower-case keys except the reserved ones, plus content-type, :authority (the
// Host) and user-agent. "-bin" values are decoded from base64; a value that is not is an error.
func MetadataFromRequest(r *http.Request) (metadata.MD, error) {
	md := make(metadata.MD, len(r.Header)+2)
	md["content-type"] = []string{r.Header.Get("Content-Type")}
	if r.Host != "" {
		md[":authority"] = []string{r.Host}
	}
	for k, vv := range r.Header {
		k = strings.ToLower(k)
		if IsReserved(k) && k != "user-agent" {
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
// them as trailers that were not declared). Reserved keys are dropped, "-bin" values are
// encoded as base64.
func AddMetadata(h http.Header, md metadata.MD, prefix string) {
	for k, vv := range md {
		if IsReserved(k) || k == "grpc-status-details-bin" {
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
