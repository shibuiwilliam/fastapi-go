#!/usr/bin/env python3
"""Generate core/testdata/lifespan_golden.json: what real FastAPI does with lifespans.

Development only (outside the core dependency policy). Run from the repository root:

    cd compat/python && uv run --frozen python -I ../../core/testdata/gen_lifespan_golden.py ../../core/testdata/lifespan_golden.json

It builds FastAPI 0.168.4 apps from declarative scenarios (the same data is stored in the
output, so that lifespan_golden_test.go builds the same apps with FastAPI Go) and records, for
each scenario, what happened under ``with TestClient(app)``: the order of the lifespan
events, whether startup and shutdown failed, and the request.state that a request saw.

Sources: docs/en/docs/advanced/events.md, testing-events.md, sub-applications.md and
tests/test_router_events.py (test_router_nested_lifespan_state,
test_router_nested_lifespan_state_overriding_by_parent, test_merged_*).

A node is an app or a router:

  {"id": "app", "ls": null | {"state": null | {...}, "fail_start": bool, "fail_stop": bool},
   "children": [node, ...],            # include_router calls, in order (the same id is the
                                       # same router object, so it can be included twice)
   "mounts": [{"path": "/sub", "app": node}]}

Every lifespan is written with try/finally around the yield, the pattern that runs its
shutdown whatever happens below it, unless the spec has "no_finally": a Python lifespan
without it skips the code after the yield when an inner lifespan fails, which a Go
ShutdownFunc cannot express (docs/compat.md). The scenarios with a "known_difference" record
that behaviour: lifespan_golden_test.go pins what FastAPI Go does instead.

The events are "<id>:start", "<id>:stop" and "request". "startup" and "shutdown" are
null or the text of the exception that TestClient raised.
"""
import json
import sys
from contextlib import asynccontextmanager

sys.dont_write_bytecode = True

from fastapi import APIRouter, FastAPI, Request  # noqa: E402
from starlette.testclient import TestClient  # noqa: E402

EVENTS: list[str] = []


def ls(state=None, fail_start=False, fail_stop=False, no_finally=False):
    d = {"state": state, "fail_start": fail_start, "fail_stop": fail_stop}
    if no_finally:
        d["no_finally"] = True
    return d


def node(id, lifespan=None, children=(), mounts=()):
    return {"id": id, "ls": lifespan, "children": list(children), "mounts": list(mounts)}


def make_lifespan(id, spec):
    @asynccontextmanager
    async def lifespan(app):
        EVENTS.append(f"{id}:start")
        if spec["fail_start"]:
            raise RuntimeError(f"{id}:start")
        if spec.get("no_finally"):
            # The plain form of the docs: the code after the yield is skipped when
            # an exception is thrown into the yield (an inner lifespan failed).
            yield spec["state"]
            EVENTS.append(f"{id}:stop")
            if spec["fail_stop"]:
                raise RuntimeError(f"{id}:stop")
            return
        try:
            yield spec["state"]
        finally:
            EVENTS.append(f"{id}:stop")
            if spec["fail_stop"]:
                raise RuntimeError(f"{id}:stop")

    return lifespan


def build(n, routers, is_app):
    kw = {}
    if n["ls"] is not None:
        kw["lifespan"] = make_lifespan(n["id"], n["ls"])
    if is_app:
        obj = FastAPI(**kw)
    elif n["id"] in routers:
        obj = routers[n["id"]]
    else:
        obj = APIRouter(**kw)
        routers[n["id"]] = obj
    for c in n["children"]:
        obj.include_router(build(c, routers, False))
    if is_app:
        @obj.get("/state")
        def state(request: Request):
            EVENTS.append("request")
            return dict(request.state._state)

        for m in n["mounts"]:
            obj.mount(m["path"], build(m["app"], {}, True))
    return obj


def run(scn):
    EVENTS.clear()
    app = build(scn["app"], {}, True)
    out = {"startup": None, "shutdown": None, "state": None, "sub_state": None}
    client = TestClient(app)
    try:
        client.__enter__()
    except BaseException as e:  # noqa: BLE001
        out["startup"] = str(e)
        out["events"] = list(EVENTS)
        return out
    try:
        out["state"] = client.get("/state").json()
        for m in scn["app"]["mounts"]:
            out["sub_state"] = client.get(m["path"] + "/state").json()
    finally:
        try:
            client.__exit__(None, None, None)
        except BaseException as e:  # noqa: BLE001
            out["shutdown"] = str(e)
    out["events"] = list(EVENTS)
    return out


def scenarios():
    s = []

    def add(name, app, known=None):
        d = {"name": name, "app": app}
        if known:
            d["known_difference"] = known
        s.append(d)

    add("no_lifespan", node("app"))
    add("app_only", node("app", ls({"k": 1})))
    add("app_no_state", node("app", ls()))
    add("router_order", node("app", ls({"a": 1}), [node("r1", ls({"b": 2}))]))
    add("nested", node("app", ls({"app": True}), [
        node("router", ls({"router": True}), [node("sub_router", ls({"sub_router": True}))])]))
    add("parent_wins", node("app", ls({"app_specific": True, "overridden": "app"}),
                             [node("router", ls({"router_specific": True, "overridden": "router"}))]))
    add("siblings", node("app", ls({"x": "app", "a": 1}), [
        node("r1", ls({"x": "r1", "y": "r1", "b": 2})),
        node("r2", ls({"x": "r2", "y": "r2", "z": "r2", "c": 3}))]))
    add("chain_then_sibling", node("app", ls({"app": 1}), [
        node("r1", ls({"r1": 1}), [node("r1a", ls({"r1a": 1})), node("r1b", ls({"r1b": 1}))]),
        node("r2", ls({"r2": 1}))]))
    add("no_state_everywhere", node("app", ls(), [node("router", ls())]))
    add("mixed_state", node("app", ls(), [node("router", ls({"router": True}), [node("sub", ls())])]))
    add("app_without_lifespan_router_with", node("app", None, [node("r1", ls({"r": 1}))]))
    add("router_without_lifespan", node("app", ls({"a": 1}), [node("r1", None, [node("r2", ls({"b": 2}))])]))
    add("start_fails_in_router", node("app", ls({"a": 1}), [node("r1", ls({"b": 2}, fail_start=True)),
                                                           node("r2", ls())]))
    add("start_fails_in_app", node("app", ls({"a": 1}, fail_start=True), [node("r1", ls())]))
    add("start_fails_in_sub_router", node("app", ls(), [
        node("r1", ls(), [node("r1a", ls(fail_start=True))]), node("r2", ls())]))
    add("start_fails_in_last", node("app", ls(), [node("r1", ls()), node("r2", ls(fail_start=True))]))
    add("stop_fails_in_router", node("app", ls(), [node("r1", ls(fail_stop=True)), node("r2", ls())]))
    add("stop_fails_in_app", node("app", ls(fail_stop=True), [node("r1", ls())]))
    r1 = node("r1", ls({"r": 1}))
    add("same_router_twice", node("app", ls({"a": 1}), [r1, r1]))
    add("sub_application_not_started", node("app", ls({"app": 1}), [], [
        {"path": "/sub", "app": node("sub", ls({"sub": 1}))}]))
    add("sub_application_parent_without_lifespan", node("app", None, [], [
        {"path": "/sub", "app": node("sub", ls({"sub": 1}))}]))
    add("sub_application_with_router", node("app", ls({"app": 1}), [node("r1", ls({"r": 1}))], [
        {"path": "/sub", "app": node("sub", ls(), [node("sr", ls({"sr": 1}))])}]))
    # Known differences: without try/finally FastAPI skips the code after the yield of the
    # outer lifespans when an inner one fails. A Go ShutdownFunc of a started lifespan runs.
    add("nofinally_start_fails_in_router", node("app", ls({"a": 1}, no_finally=True), [
        node("r1", ls(fail_start=True))]),
        known="the shutdown of a lifespan that started always runs")
    add("nofinally_start_fails_in_sub_router", node("app", ls(no_finally=True), [
        node("r1", ls(no_finally=True), [node("r1a", ls(fail_start=True))])]),
        known="the shutdown of a lifespan that started always runs")
    add("nofinally_stop_fails_in_router", node("app", ls(no_finally=True), [
        node("r1", ls(fail_stop=True, no_finally=True))]),
        known="the shutdown of a lifespan that started always runs")
    return s


def main():
    out = {"fastapi": "0.168.4", "scenarios": []}
    for scn in scenarios():
        r = run(scn)
        out["scenarios"].append({**scn, "result": r})
    json.dump(out, sys.stdout if len(sys.argv) < 2 else open(sys.argv[1], "w"),
              indent=1, sort_keys=True)


if __name__ == "__main__":
    main()
