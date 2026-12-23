#!/usr/bin/env python3
"""Generate middleware/testdata/proxyheaders_golden.json.gz: what real uvicorn does.

Development only (outside the core dependency policy). Run from the repository root:

    uv run --python 3.13 --no-project python -I middleware/testdata/gen_proxyheaders_golden.py middleware/testdata/proxyheaders_golden.json.gz

It runs uvicorn's uvicorn/middleware/proxy_headers.py from the reference checkout (.ref/uvicorn, the
commit of CLAUDE.md section 2, which is a little ahead of the 0.54.0 wheel; FASTAPI_GO_REF names
the .ref directory when the script runs outside the main work tree). The module needs nothing but
the standard library and uvicorn._types, so the uvicorn package itself (and its dependencies) is
not imported: a stub package stands in for it.

Three tables are recorded:

    trust    (trusted_hosts, host) -> host in _TrustedHosts(trusted_hosts)
    hostport (value) -> _parse_host_port(value)
    xff      (trusted_hosts, x_forwarded_for) -> _TrustedHosts.get_trusted_client_address(...)
    scope    ProxyHeadersMiddleware on a hand-built scope: (trusted_hosts, scope type, client,
             scheme, headers) -> (scheme, client) after the middleware

Header values and every string that comes from a header are Latin-1 strings (one character per
byte), as ASGI hands them over; the Go test converts them back to bytes. trusted_hosts is a string
(the comma separated form) or a list, as uvicorn takes both.

The output is gzip with modification time 0, so regenerating gives the same bytes.
"""
import asyncio
import gzip
import itertools
import json
import os
import sys
import types

sys.dont_write_bytecode = True

_REF = os.path.join(
    os.environ.get("FASTAPI_GO_REF", os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "..", ".ref")),
    "uvicorn",
    "uvicorn",
)
_pkg = types.ModuleType("uvicorn")
_pkg.__path__ = [_REF]
sys.modules["uvicorn"] = _pkg

from uvicorn.middleware.proxy_headers import (  # noqa: E402
    ProxyHeadersMiddleware,
    _parse_host_port,
    _TrustedHosts,
)

NOTHING = []
EVERYTHING = "*"
EVERYTHING_LIST = ["*"]
IPV4_ADDRESSES = "127.0.0.1, 10.0.0.1"
IPV4_NETWORKS = ["127.0.0.0/8", "10.0.0.0/8"]
IPV6_ADDRESSES = [
    "2001:db8::",
    "2001:0db8:0001:0000:0000:0ab9:C0A8:0102",
    "2001:db8:3333:4444:5555:6666:1.2.3.4",
    "::11.22.33.44",
]
IPV6_NETWORKS = "2001:db8:abcd:0012::0/64"
LITERALS = "some-literal , unix:///foo/bar  ,  /foo/bar, garba*gewith*"
ODD = [
    "10.0.0.0/255.0.0.0",  # a netmask
    "192.168.0.0/0.0.255.255",  # a hostmask
    "172.16.0.0/012",  # a prefix length with a leading zero
    "1.2.3.4/24",  # host bits set: not a network, so a literal
    "10.0.0.0/33",
    "::1/128",
    "::ffff:10.0.0.0/104",
    "fe80::1%eth0",  # an address with a scope id
    "fe80::/10",
    "10.0.0.0/",
    "/",
    "01.2.3.4",  # a leading zero is not an address
    "::ffff:1.2.3.4",
    "unix:",
    "",
]

TRUSTED_INITS = [
    NOTHING,
    EVERYTHING,
    EVERYTHING_LIST,
    ["*", "1.2.3.4"],  # "*" among others is a literal
    " * ",
    "*,",
    IPV4_ADDRESSES,
    IPV4_NETWORKS,
    IPV6_ADDRESSES,
    IPV6_NETWORKS,
    LITERALS,
    ODD,
    "",
    "127.0.0.1",
    ["127.0.0.1"],
    "127.0.0.1, 10.0.0.0/8",
    ["127.0.0.0/24", "10.0.0.1"],
    ["127.0.0.1", "1.2.3.4"],
]

TEST_HOSTS = [
    "127.0.0.0", "127.0.0.1", "127.1.1.1", "127.255.255.255", "10.0.0.0", "10.0.0.1", "10.1.1.1",
    "10.255.255.255", "192.168.0.0", "192.168.0.1", "192.168.255.255", "1.1.1.1", "1.2.3.4", "9.9.9.9",
    "2001:db8::", "2001:db8:abcd:0012::0", "2001:db8:abcd:0012::1:1", "::", "::1",
    "2001:db8:3333:4444:5555:6666:102:304", "2001:db8:3333:4444:5555:6666:1.2.3.4", "::b16:212c",
    "a:b:c:d::", "::a:b:c:d", "2001:DB8::", "2001:0DB8:0:0:0:0:0:0", "2001:db8:1:0:0:ab9:c0a8:102",
    "some-literal", "unix:///foo/bar", "/foo/bar", "*", "another-literal", "unix:///another/path",
    "/another/path", "", "garba*gewith*", "unix:", "unix: ",
    "::ffff:1.2.3.4", "::ffff:10.0.0.1", "::ffff:127.0.0.1", "::ffff:a00:1", "fe80::1%eth0", "fe80::1%eth1",
    "fe80::1", "fe80::1%", "fe80::1%a%b", "10.0.0.255", "10.0.1.1", "192.168.1.1", "172.16.0.1",
    "172.16.5.5", "01.2.3.4", "1.2.3", "1.2.3.4.5", "256.1.1.1", "1.2.3.4\n", " 1.2.3.4", "127.0.0.1 ",
    "0x7f.0.0.1", "ÿ", "\xe9", "[::1]", "1.2.3.4:80", "٣.٣.٣.٣", "1" * 300,
]

HOSTPORTS = [
    "1.2.3.4", "1.2.3.4:1234", "1.2.3.4:0", "1.2.3.4:notaport", "1.2.3.4:", "1.2.3.4:+80", "1.2.3.4:-1",
    "1.2.3.4: 80", "1.2.3.4:80 ", "1.2.3.4:1_0", "1.2.3.4:1__0", "1.2.3.4:_1", "1.2.3.4:1_", "1.2.3.4:0x10",
    "1.2.3.4:1.5", "1.2.3.4:65535", "1.2.3.4:65536", "1.2.3.4:99999999999", "1.2.3.4:007", "1.2.3.4:\xa080",
    "1.2.3.4:\x0b80", "1.2.3.4:²", ":80", ":", "::", "::1", "2001:db8::1", "2001:db8::1:80",
    "[2001:db8::1]", "[2001:db8::1]:443", "[2001:db8::1]:notaport", "[2001:db8::1]:", "[2001:db8::1]extra",
    "[2001:db8::1", "[", "[]", "[]:80", "[:80", "[]:", "[::1]:-5", "[::1]: 5", "[::1] :5", "[::1]:5]",
    "[a]b]:5", "[[::1]]:5", "host", "host:80", "host:80:90", "unix:", "unix:///foo", "\xf0\xfd\xfd\xfd",
    "", " ", "a:b", "a:1:b",
]

XFFS = [
    "", " ", ",", " , ", ", , ", " , 10.0.0.1", "9.9.9.9 , , , 10.0.0.1", ", , 9.9.9.9", ", , 9.9.9.9, , ",
    "1.2.3.4", "1.2.3.4, 10.0.2.1, 192.168.0.2", "1.2.3.4:1234, [2001:db8::1]:8080, 192.168.0.2:9000",
    "1.2.3.4, \xf0\xfd\xfd\xfd, unix:, ::1", "203.0.113.66, 198.51.100.23, 127.0.0.1",
    "127.0.0.1", "127.0.0.1, 127.0.0.1", "10.0.0.1, 10.0.0.2", "2001:db8::1", "[2001:db8::1]:443",
    "1.2.3.4:notaport", "[2001:db8::1]:notaport", "[2001:db8::1]extra", "[2001:db8::1",
    "\xa01.2.3.4\xa0", "1.2.3.4\x85", "1.2.3.4\x1f, 10.0.0.1", "some-literal", "unix:, 1.2.3.4",
    "1.2.3.4, unix:///foo/bar", "9.9.9.9, /foo/bar", "8.8.8.8:ÿ", "[::1]:80, 10.0.0.1",
    "1.2.3.4,10.0.0.1,10.0.0.2", "a,b,c", ",,,1.2.3.4", "1.2.3.4,,,",
]

PROTOS = [None, "", "http", "https", "ws", "wss", "HTTPS", " https ", "\xa0https", "https\x85", "asdf", "http s", "ftp"]

SCOPE_TRUSTED = [
    "127.0.0.1", ["127.0.0.1"], "*", ["*"], [], ["127.0.0.1", "10.0.0.1"], "127.0.0.1, 10.0.0.0/8",
    ["192.168.0.2", "127.0.0.1"], ["127.0.0.1", "2001:db8::/32", "192.168.0.2"], "192.168.0.1",
    ["127.0.0.1", "1.2.3.4"], "some-literal",
]
SCOPE_CLIENTS = [("127.0.0.1", 123), ("10.0.0.1", 4000), ("::1", 1), ("192.168.0.1", 5), ("some-literal", 9), None]


def trust_case(init, host):
    t = _TrustedHosts(init)
    return {"init": init, "host": host, "want": host in t}


def run_scope(init, typ, client, scheme, headers):
    seen = {}

    async def app(scope, receive, send):
        seen["scheme"] = scope["scheme"]
        seen["client"] = scope["client"]

    async def receive():  # pragma: no cover
        return {"type": "http.disconnect"}

    async def send(message):  # pragma: no cover
        return None

    scope = {
        "type": typ,
        "scheme": scheme,
        "client": client,
        "headers": [(k.encode("latin1"), v.encode("latin1")) for k, v in headers],
    }
    asyncio.run(ProxyHeadersMiddleware(app, init)(scope, receive, send))
    return {
        "init": init, "type": typ, "client": list(client) if client else None, "scheme": scheme,
        "headers": headers, "want_scheme": seen["scheme"],
        "want_client": list(seen["client"]) if seen["client"] else None,
    }


def main(out):
    trust = [trust_case(i, h) for i in TRUSTED_INITS for h in TEST_HOSTS]

    hostport = []
    for v in HOSTPORTS:
        h, p = _parse_host_port(v)
        hostport.append({"value": v, "host": h, "port": p})

    xff = []
    for init in TRUSTED_INITS:
        t = _TrustedHosts(init)
        for v in XFFS:
            h, p = t.get_trusted_client_address(v)
            xff.append({"init": init, "xff": v, "host": h, "port": p})

    scope = []
    for init, client in itertools.product(SCOPE_TRUSTED, SCOPE_CLIENTS):
        for typ in ("http", "websocket"):
            for f in XFFS[:20] + [None]:
                for proto in PROTOS:
                    headers = []
                    if f is not None:
                        headers.append(["x-forwarded-for", f])
                    if proto is not None:
                        headers.append(["x-forwarded-proto", proto])
                    if not headers and (typ == "websocket" or client != SCOPE_CLIENTS[0]):
                        continue
                    scope.append(run_scope(init, typ, client, "http" if typ == "http" else "ws", headers))
    # Repeated headers: the values of x-forwarded-for are joined, the last x-forwarded-proto wins.
    dup = [
        [["x-forwarded-for", "203.0.113.66, 198.51.100.23"], ["x-forwarded-for", "127.0.0.1"]],
        [["x-forwarded-for", "1.2.3.4"], ["x-forwarded-for", "10.0.0.1"], ["x-forwarded-proto", "https"], ["x-forwarded-proto", "https"]],
        [["x-forwarded-proto", "https"], ["x-forwarded-proto", "http"]],
        [["x-forwarded-proto", "http"], ["x-forwarded-proto", "https"]],
        [["x-forwarded-proto", "https"], ["x-forwarded-proto", "bogus"]],
        [["x-forwarded-for", "1.2.3.4"], ["x-forwarded-for", ""]],
        [["x-forwarded-for", ""], ["x-forwarded-for", "1.2.3.4"]],
        [["x-forwarded-for", "1.2.3.4,"], ["x-forwarded-for", "10.0.0.1"]],
        [["x-forwarded-for", "1.2.3.4"], ["x-forwarded-for", ""], ["x-forwarded-for", "10.0.0.1"]],
        [["x-forwarded-for", "9.9.9.9,"], ["x-forwarded-for", " 10.0.0.1"]],
    ]
    for init in (["127.0.0.1", "10.0.0.1"], "127.0.0.1", "*"):
        for headers in dup:
            for typ in ("http", "websocket"):
                scope.append(run_scope(init, typ, ("127.0.0.1", 12345), "http" if typ == "http" else "ws", headers))

    doc = {"uvicorn_ref": "2a9369d", "trust": trust, "hostport": hostport, "xff": xff, "scope": scope}
    data = json.dumps(doc, ensure_ascii=True, separators=(",", ":")).encode()
    with open(out, "wb") as f:
        with gzip.GzipFile(filename="", mode="wb", fileobj=f, mtime=0, compresslevel=9) as z:
            z.write(data)
    print(f"{out}: trust={len(trust)} hostport={len(hostport)} xff={len(xff)} scope={len(scope)}")


if __name__ == "__main__":
    main(sys.argv[1])
