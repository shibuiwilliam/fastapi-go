"""Differential test input generator: random OpenAPI documents plus FastAPI's output for them.

Writes rN.in.json / rN.golden.json pairs into OUT_DIR. The Go test TestDifferential
(openapi/diff_test.go) decodes every .in.json, encodes it again and compares the
bytes with the .golden.json produced here by the reference FastAPI.

    uv run --no-project --with pydantic --with typing_extensions --with annotated-doc \\
        --with typing-inspection --with anyio --with opentelemetry-api --with email-validator \\
        python3 -I openapi/testdata/gen_random.py REPO_ROOT SEED COUNT OUT_DIR
    OPENAPI_DIFF_DIR=OUT_DIR go test -run TestDifferential ./openapi/

Empty strings are generated only for the Schema string keywords (*string in Go);
the other models treat "" as absent, so the generator avoids them there (see the
package documentation). Development only.
"""
import sys, types, json, random, os
root=sys.argv[1]
sys.path[:0]=[os.path.join(root,".ref","fastapi"),os.path.join(root,".ref","starlette")]
m=types.ModuleType("starlette._version");m.__version__="1.10.0";sys.modules["starlette._version"]=m
from fastapi.openapi.models import OpenAPI
from fastapi.encoders import jsonable_encoder
from pydantic import ValidationError
R=random.Random(int(sys.argv[2]))
N=int(sys.argv[3])
out=sys.argv[4]
os.makedirs(out, exist_ok=True)
def shuffle(items):
    items=list(items); R.shuffle(items); return dict(items)
def maybe(p=0.5): return R.random()<p
def word(): return R.choice(["a","b","item","Item","x-ext","x-n","q","a b","é","tag","default","200","422","4XX"])
def anyval(depth=0):
    c=R.randrange(9 if depth<2 else 6)
    if c==0: return None
    if c==1: return R.choice([True,False])
    if c==2: return R.choice([0,1,-5,10**20,3])
    if c==3: return R.choice([0.0,1.0,0.1,1e20,1e-5,-0.0,2.5e-8,123456.789])
    if c==4: return R.choice(["","s","<&>"," ","é\n"])
    if c==5: return word()
    if c==6: return [anyval(depth+1) for _ in range(R.randrange(3))]
    return {word()+str(i):anyval(depth+1) for i in range(R.randrange(3))}
def extras(d,p=0.2):
    if maybe(p):
        for i in range(R.randrange(1,3)): d["x-%s%d"%(word(),i)]=anyval(1)
    return d
def opt(d,k,v,p=0.5):
    if maybe(p): d[k]=v() if callable(v) else v
def schema(depth=0):
    if depth>2 and maybe(0.7): return {"type":R.choice(["string","integer","number","boolean"])}
    if maybe(0.05): return R.choice([True,False])
    d={}
    opt(d,"$ref","#/components/schemas/"+word(),0.1)
    opt(d,"type",lambda:R.choice(["string","integer","object","array","null",["string","null"],["integer"]]),0.6)
    for k in ["minimum","maximum","exclusiveMinimum","exclusiveMaximum","multipleOf"]:
        opt(d,k,lambda:R.choice([0,1,5,100,0.5,1.0,1e20,-3,1e-7]),0.12)
    for k in ["minLength","maxLength","minItems","maxItems"]:
        opt(d,k,lambda:R.choice([0,1,50]),0.1)
    for k in ["title","description","pattern","format"]: opt(d,k,lambda:R.choice(["","t","D d"]),0.15)  # Schema strings keep ""
    for k in ["default","const","example"]: opt(d,k,lambda:anyval(),0.15)
    opt(d,"enum",lambda:[anyval(2) for _ in range(R.randrange(3))],0.1)
    opt(d,"examples",lambda:[anyval(2) for _ in range(R.randrange(3))],0.1)
    opt(d,"required",lambda:[word() for _ in range(R.randrange(3))],0.15)
    for k in ["deprecated","readOnly","writeOnly","uniqueItems"]: opt(d,k,lambda:R.choice([True,False]),0.08)
    if depth<3:
        opt(d,"properties",lambda:{word()+str(i):schema(depth+1) for i in range(R.randrange(3))},0.3)
        opt(d,"items",lambda:schema(depth+1),0.15)
        for k in ["allOf","anyOf","oneOf","prefixItems"]: opt(d,k,lambda:[schema(depth+1) for _ in range(R.randrange(3))],0.08)
        for k in ["not","if","then","else","additionalProperties","contains","propertyNames"]: opt(d,k,lambda:schema(depth+1),0.05)
        opt(d,"$defs",lambda:{word():schema(depth+1)},0.05)
    opt(d,"discriminator",lambda:{"propertyName":"p","mapping":{"a":"b"}},0.05)
    opt(d,"xml",lambda:extras({"name":"n","wrapped":maybe()},0.3),0.05)
    opt(d,"externalDocs",lambda:{"url":"http://e.com","description":"d"},0.03)
    opt(d,"dependentRequired",lambda:{"a":["b"]},0.03)
    return shuffle(extras(d,0.1).items())
def example():
    d={}
    opt(d,"summary","s",0.5); opt(d,"description","d",0.3); opt(d,"value",lambda:anyval(),0.5)
    opt(d,"externalValue","http://e.com",0.05); opt(d,"$ref","#/x",0.1)
    return shuffle(extras(d).items())
def mediatype():
    d={}
    opt(d,"schema",lambda:schema(),0.8); opt(d,"example",lambda:anyval(),0.2)
    opt(d,"examples",lambda:{word():example() for _ in range(R.randrange(3))},0.3)
    opt(d,"encoding",lambda:{word():shuffle(extras({"contentType":"x/y","style":"form","explode":maybe()}).items())},0.1)
    return shuffle(extras(d).items())
def header():
    d={}
    opt(d,"description","d"); opt(d,"required",lambda:maybe(),0.3); opt(d,"schema",lambda:schema(2),0.7)
    opt(d,"deprecated",lambda:maybe(),0.1); opt(d,"style","simple",0.1); opt(d,"explode",lambda:maybe(),0.1)
    opt(d,"example",lambda:anyval(),0.1); opt(d,"$ref","#/h",0.05)
    return shuffle(extras(d).items())
def response():
    d={}
    if maybe(0.95): d["description"]=R.choice(["ok","","Successful Response"])
    opt(d,"headers",lambda:{word():header()},0.2)
    opt(d,"content",lambda:{R.choice(["application/json","text/plain","a/b"]):mediatype() for _ in range(R.randrange(3))},0.7)
    opt(d,"links",lambda:{word():shuffle(extras({"operationId":"o","parameters":{"p":anyval()},"requestBody":anyval(),"server":{"url":"/s"}}).items())},0.1)
    return shuffle(extras(d,0.1).items())
def param():
    d={"name":word(),"in":R.choice(["query","header","path","cookie"])}
    opt(d,"required",lambda:maybe()); opt(d,"description","d",0.3); opt(d,"schema",lambda:schema(2),0.9)
    opt(d,"deprecated",lambda:maybe(),0.1); opt(d,"example",lambda:anyval(),0.1)
    return shuffle(extras(d,0.1).items())
def operation():
    d={}
    opt(d,"tags",lambda:[word() for _ in range(R.randrange(3))],0.6)
    for k in ["summary","description","operationId"]: opt(d,k,lambda:R.choice(["s","x"]),0.5)
    opt(d,"externalDocs",lambda:{"url":"http://e.com"},0.04)
    opt(d,"parameters",lambda:[param() for _ in range(R.randrange(3))],0.15)
    opt(d,"requestBody",lambda:shuffle(extras({"content":{"application/json":mediatype()},"required":maybe(),"description":"d"}).items()),0.4)
    opt(d,"responses",lambda:{(R.choice(["200","422","default","x-r"]) if i else "200"):(response() if maybe(0.9) else anyval()) for i in range(R.randrange(1,4))},0.9)
    opt(d,"callbacks",lambda:{word():{"{$e}":pathitem(1)}},0.05)
    opt(d,"deprecated",lambda:maybe(),0.2)
    opt(d,"security",lambda:[{word():[word()]} for _ in range(R.randrange(3))],0.2)
    opt(d,"servers",lambda:[{"url":"/s"}],0.05)
    return shuffle(extras(d,0.1).items())
def pathitem(depth=0):
    d={}
    opt(d,"summary","s",0.2); opt(d,"description","d",0.2); opt(d,"$ref","#/p",0.03)
    for mth in ["get","put","post","delete","options","head","patch","trace"]:
        if depth==0 or mth in("get","post"): opt(d,mth,operation,0.25)
    opt(d,"parameters",lambda:[param()],0.05)
    opt(d,"servers",lambda:[{"url":"/s"}],0.03)
    return shuffle(extras(d,0.1).items())
def secscheme():
    c=R.randrange(6)
    if c==0: return shuffle({"type":"apiKey","in":R.choice(["query","header","cookie"]),"name":"n","description":"d"}.items())
    if c==1: return shuffle({"type":"http","scheme":R.choice(["basic","bearer","digest"]),"bearerFormat":"JWT"}.items())
    if c==2: return shuffle({"type":"oauth2","flows":{"password":{"tokenUrl":"t","scopes":{"a":"b"}},"implicit":{"authorizationUrl":"a","scopes":{}}}}.items())
    if c==3: return {"type":"openIdConnect","openIdConnectUrl":"http://o"}
    if c==4: return {"$ref":"#/components/securitySchemes/x"}
    return shuffle({"type":"http","scheme":"basic","x-a":None}.items())
def doc():
    d={"openapi":"3.1.0","info":shuffle(extras({"title":"t","version":"1","summary":R.choice([None,"s"]),"description":R.choice([None,"d"]),"contact":R.choice([None,{"name":"n","url":"http://x.com","email":"a@b.co"}]),"license":R.choice([None,{"name":"l","url":"http://l.com/x"}])}).items())}
    opt(d,"servers",lambda:[shuffle({"url":R.choice(["/","http://a.com"]),"description":"d","variables":{"v":{"default":"x","enum":["x","y"]}}}.items())],0.3)
    opt(d,"paths",lambda:{R.choice(["/a","/b/{id}","/c","x-ext","/d"])+str(i):(pathitem() if maybe(0.95) else anyval()) for i in range(R.randrange(1,5))},0.9)
    opt(d,"webhooks",lambda:{word():pathitem(1)},0.1)
    comp={}
    opt(comp,"schemas",lambda:{word()+str(i):schema() for i in range(R.randrange(4))},0.7)
    opt(comp,"responses",lambda:{word():response()},0.1)
    opt(comp,"parameters",lambda:{word():param()},0.1)
    opt(comp,"examples",lambda:{word():example()},0.1)
    opt(comp,"headers",lambda:{word():header()},0.1)
    opt(comp,"securitySchemes",lambda:{word()+str(i):secscheme() for i in range(R.randrange(1,4))},0.4)
    opt(comp,"callbacks",lambda:{word():R.choice([{"{$a}":pathitem(1)},{"$ref":"#/c"},anyval()])},0.1)
    opt(comp,"pathItems",lambda:{word():pathitem(1)},0.1)
    opt(d,"components",lambda:shuffle(extras(comp).items()),0.8)
    opt(d,"security",lambda:[{word():[word()]}],0.2)
    opt(d,"tags",lambda:[shuffle({"name":word(),"description":"d","externalDocs":{"url":"http://t.com"}}.items())],0.3)
    opt(d,"externalDocs",lambda:{"url":"https://docs.com"},0.2)
    return shuffle(extras(d,0.2).items())
n=0
for i in range(N):
    d=doc()
    text=json.dumps(d,ensure_ascii=False)
    d=json.loads(text)
    try: o=jsonable_encoder(OpenAPI(**d),by_alias=True,exclude_none=True)
    except ValidationError: continue
    g=json.dumps(o,separators=(",",":"),ensure_ascii=False,allow_nan=False)
    open(os.path.join(out,"r%04d.in.json"%i),"w").write(text)
    open(os.path.join(out,"r%04d.golden.json"%i),"w").write(g)
    n+=1
print("wrote",n)
