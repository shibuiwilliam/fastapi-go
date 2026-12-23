<!-- pydantic / pydantic-core 実装の調査ノート
     参照実装: pydantic 2.14.4 @1642a81 (2026-11-19)。pydantic-core 2.50.5 は同リポジトリの pydantic-core/ サブツリーに同梱
     （FastAPI 0.168.4 @7cc661e の uv.lock が固定する版と一致）。ソースは .ref/pydantic（make ref で取得）。
     .ref/pydantic-core は .ref/pydantic/pydantic-core への symlink。
     2026-12-23 にソース精読と実行確認で作成。実装時は必ず原典で再確認すること。 -->

# pydantic 2.14.4 / pydantic-core 2.50.5 調査ノート（FastAPI Go の `schema/` 向け）

`schema/` パッケージ（P1-03 lax 変換、P1-05 制約とエラー文言、P1-07 JSON Schema、P1-14 命名規則）の実装に必要な挙動を、原典のソースから抜き出したノートである。

- **パス表記**:
  - `core:` は `.ref/pydantic-core/`（= `.ref/pydantic/pydantic-core/`）。例: `core:src/errors/types.rs`。
  - `py:` は `.ref/pydantic/pydantic/`。例: `py:json_schema.py`。
  - `fa:` は `.ref/fastapi/fastapi/`。
- **タグ**:
  - **[VERIFIED]**: 実行して確認した挙動。確認環境は scratchpad の venv（Python 3.13、uv キャッシュの pydantic 2.14.4 / pydantic-core 2.50.5 / starlette 1.10.0 をオフラインで導入）。FastAPI は `.ref/fastapi` を `python -I -B` で読み込み、`.ref` にバイトコードを書いていない。
  - **[FA]**: FastAPI 側の挙動。詳細は `docs/reference/fastapi-core.md` と `docs/reference/fastapi-openapi-security-starlette.md` を参照。
  - **要確認**: 原典で確定できていない点。推測で埋めていない。
- **`.ref` にない外部 crate**: 文言の一部は外部 crate が出す。版は `core:Cargo.lock` から取った。
  - speedate 0.18.0（日時のパースと文言）: upstream の tag `v0.18.0` を読んだ。
  - uuid 1.23.4（UUID のパースと文言）: upstream の tag `v1.23.4` を読んだ。
  - url 2.5.8（URL の文言）: ローカルの cargo registry で読んだ。
  - jiter 0.19.0（整数文字列のパース）: 読んでいない。§3.2 は挙動の実測で補った。
  - regex 1.13.1（`pattern`）。
  - これらを `.ref` に置くかどうかは未決（報告の followups を参照）。

---

## 0. 版の選定と、FastAPI からの呼ばれ方

### 0.1 版

- **FastAPI の要求**: `.ref/fastapi/pyproject.toml` の実行時依存は `pydantic>=2.9.0`（`<3.0.0` は extras 側）。FastAPI 自身のテストは `.ref/fastapi/uv.lock` で **pydantic 2.14.4 / pydantic-core 2.50.5** に固定されている。
- **最新安定版**: 2026-12-23 時点の pydantic の最新安定 tag は `v2.14.4`（commit `1642a816171707dd8c58da6fff8061a59348402c`、2026-11-19）。uv.lock と一致するので、これを採用した。
- **pydantic-core の構成**:
  - 別リポジトリ `pydantic/pydantic-core` の tag は v2.41.5 で止まっている。現在は pydantic リポジトリの `pydantic-core/` サブツリーにある。
  - `v2.14.4` の `pyproject.toml` は `pydantic-core==2.50.5` を要求し、`pydantic-core/Cargo.toml` の version も 2.50.5 である。
  - したがって clone は pydantic の 1 本だけにした。`make ref` は `.ref/pydantic-core` を `pydantic/pydantic-core` への symlink として作る。

### 0.2 FastAPI が pydantic を呼ぶ方法（互換の前提）

`fa:_compat/v2.py:ModelField.validate` は次のように呼ぶ。

```
TypeAdapter(Annotated[annotation, *metadata, Field(**attrs)], config=...)
    .validate_python(value, from_attributes=True)
```

失敗すると `exc.errors(include_url=False)` に loc の接頭辞（`"query"` など）を付け、`RequestValidationError` にする。ハンドラはそれを `jsonable_encoder` に通して 422 で返す [FA]。ここから次の帰結が出る。Go の `schema` はこの「Python モード・lax・from_attributes=True」の意味論を再現する。

1. **メッセージは常に Python 用テンプレート**（`message_template_python`）になる。
   - 例: `list_type` は `"Input should be a valid list"`（JSON 用の "a valid array" ではない）。
   - `dict_type` は `"Input should be a valid dictionary"`。
   - `none_required` は `"Input should be None"`。
2. **入力値は Python オブジェクト**である。
   - path / query / header / cookie / form の値は `str`（複数値なら `list[str]`）。
   - JSON body は `json.loads` の結果（`dict` / `list` / `str` / `int` / `float` / `bool` / `None`）。
   - Python の `json.loads` は次の値を受理する [VERIFIED]。これらがそのまま検証器に渡る。
     - `NaN` / `Infinity` / `-Infinity` のリテラル
     - 任意桁の整数
     - `1e400`（`inf` になる）
3. **`from_attributes=True` はネストしたモデルにも伝播する。**
   - モデル型に dict 以外が来ると、必ず `model_attributes_type` になる（`model_type` にはならない）。
   - トップレベル、ネストしたフィールド、list の要素、union の候補のいずれでも同じ [VERIFIED]。
4. **`url` キーは出ない。**
5. **パラメータ欠損は FastAPI が作る。**
   - `fa:_compat/v2.py:get_missing_field_error` が生成する。
   - 形は `{"type":"missing","loc":[...],"msg":"Field required","input":null}`。
6. **レスポンス検証も同じ `ModelField.validate` を通る** [FA]。

### 0.3 タスク別の参照先

| タスク | 主に読む節 |
|---|---|
| P1-03（文字列からの lax 変換） | §3.1–§3.13、§3.10（speedate の文言）、§2 |
| P1-04（JSON デコードとエラー集約） | §1、§2、§3.14–§3.16、付録 A |
| P1-05（制約と文言） | §1.2–§1.4、§2、§3.18 |
| P1-07（JSON Schema） | §4 |
| P1-14（命名規則） | §4.7、§4.8 |

---

## 1. エラー 1 件の構造

### 1.1 dict の形（`core:src/errors/validation_exception.rs:PyLineError::as_dict`）

**キーの順序**は `type`, `loc`, `msg`, `input`, `ctx`, `url` である。

- `ctx` は値があるときだけ出る。
- `url` は `include_url=False` なので出ない。

**各キーの中身**は次のとおり。

- **`type`**: `ErrorType::type_string()`。
  - enum のバリアント名を strum で snake_case にしたもの（例: `TimeDeltaType` → `time_delta_type`、`IntParsingSize` → `int_parsing_size`）。一覧は §2 にある。
  - カスタムエラーの場合は利用者が指定した文字列になる。
- **`loc`**: tuple（JSON では配列）。
  - 内部では逆順の Vec で持ち、外側の要素を push して組み立てる（`core:src/errors/location.rs`）。
  - 要素は `str` か `int` である。
  - Python の dict のキーが `str` でも `int` でもないときは `repr` 文字列になる（`core:src/input/input_python.rs` の `From<&Bound<PyAny>> for LocItem`）。
- **`msg`**: `ErrorType::render_message(py, InputType::Python)` の結果（§1.2）。
- **`input`**: 失敗した地点の入力値。
  - モデル内の `missing` では、そのモデルへの入力 dict 全体になる [VERIFIED]。
  - FastAPI のパラメータ欠損では `null` になる [FA]。
- **`ctx`**: `ErrorType::py_dict`。
  - バリアントのフィールドを**宣言順**に入れ、そのあとカスタム context をマージする。
  - 空なら `ctx` キー自体を出さない。
  - 宣言順が JSON のキー順になる。例: `too_short` は `{"field_type","min_length","actual_length"}` の順 [VERIFIED]。

### 1.2 メッセージのレンダリング（`core:src/errors/types.rs:ErrorType::render_message`）

- **置換の仕組み**: テンプレート中の `{name}` を ctx の値の文字列表現で置き換えるだけである（`render!` / `to_string_render!` マクロ）。
- **`{expected_plural}`**: 基準値が 1 なら `""`、それ以外は `"s"` になる（`plural_s`）。基準値は次のいずれか。
  - `min_length` / `max_length`
  - `max_digits` / `decimal_places` / `whole_digits`
  - 例: `"String should have at least 1 character"` と `"... at least 2 characters"` [VERIFIED]。
- **数値の文字列化**（`types.rs:Number` の `Display`）:
  - Int は 10 進表記にする。
  - Float は Rust の `f64` の `Display` で書く。最短の往復表現で、指数表記にはしない。
    - 例: `1.0` → `"1"`、`0.1` → `"0.1"`、`1e20` → `"100000000000000000000"` [VERIFIED]、`1e-7` → `"0.0000001"`。
  - Go では `strconv.FormatFloat(f, 'f', -1, 64)` が同じ出力になる。
- **`too_long` で `actual_length` が None の場合**: `"more"` と書く（例: `"... at most 1 item after validation, not more"`）。
- **`value_error` / `assertion_error`**: 例外の `str()` を埋め込む。例外が None なら `"None"` になる。
- **カスタムエラー**: `PydanticCustomError.format_message` を使う。ctx の各キー `{k}` を `str(v)` で置換する。

### 1.3 ctx の値の型と、FastAPI での JSON 化

FastAPI は errors を `jsonable_encoder` に通す [FA]。結果の型は次のとおり [VERIFIED]。

| 状況 | ctx の Python 値 | 422 の JSON | 例 |
|---|---|---|---|
| int フィールドの数値制約 | `int` | 整数 | `Field(ge=1)` → `"ctx":{"ge":1}`、msg `"... greater than or equal to 1"` |
| float フィールドの数値制約 | `float`（`f64` で保持） | 小数 | `Field(gt=0)` on float → `"ctx":{"gt":0.0}`、msg `"Input should be greater than 0"` |
| Decimal の数値制約 | `Decimal` | FastAPI の `decimal_encoder`（指数が 0 以上なら int、それ以外は float） | `"ctx":{"gt":0}` |
| date / datetime の比較制約 | `str`（speedate の Display） | 文字列 | `"ctx":{"gt":"2020-01-01"}`、msg `"Input should be greater than 2020-01-01"` |
| 長さ制約 | `int` | 整数 | `"ctx":{"min_length":1}` |
| `too_long` で長さが確定しない場合 | `None` | `null` | set / dict の `max_length` 超過（§3.14） |
| `value_error` / `assertion_error` の `error` | 例外オブジェクト | **`{}`** | `"ctx":{"error":{}}` |
| パースエラーの `error` | `str` | 文字列 | `"ctx":{"error":"input is too short"}` |
| `enum` / `literal_error` の `expected` | `str` | 文字列 | `"ctx":{"expected":"'red' or 'green'"}` |

### 1.4 エラーの順序と収集

- **モデル**（`core:src/validators/model_fields.rs`）:
  - フィールド宣言順に各フィールドのエラーを並べる。
  - そのあと、余分なキーの `extra_forbidden` を入力順に並べる [VERIFIED]。
- **list / tuple / set**（`core:src/validators/list.rs:ListValidator::validate`、`core:src/input/return_enums.rs:validate_iter_to_vec`、`MaxLengthCheck::incr`）:
  - 要素のエラーは index 順に、loc の末尾に index を付けて集める。
  - **`max_length` の超過は反復中に判定する。** 超過した時点で `too_long` だけを返し、それまでに集めた要素エラーは捨てる。
  - **`min_length` は全要素を検証したあと、要素エラーがない場合にだけ判定する。** 要素エラーがあれば `too_short` は出ない。
- **dict**（`core:src/validators/dict.rs`）:
  - キーのエラーは loc `(key, "[key]")`、値のエラーは loc `(key,)` になる [VERIFIED]。
- **スカラー 1 値**: エラーは最大 1 件である。制約は固定順で検査し、最初の違反で返る（§3.18）。
- **Union**: 各候補のエラーに、候補のラベルを loc として付けて並べる（§3.16）。
- **パラメータ間**: FastAPI はすべてのパラメータのエラーを集めてから 422 にする [FA]。

---

## 2. エラー型一覧（`core:src/errors/types.rs`）

### 2.1 一覧の読み方

- **出典**: `error_types!` マクロの enum 定義、`message_template_python`、`message_template_json` から作った。全 112 型で、件数は `pydantic_core._pydantic_core.list_all_errors()` で確認した [VERIFIED]。
- **ctx 列**: 宣言順（= JSON のキー順）で並べた。
- **JSON テンプレート列**: Python 用と異なるものだけを書いた。FastAPI は使わないが、参考として載せる。
- **区分列**:
  - ★: FastAPI の 422 で日常的に出る。P1-05 で必須。
  - ☆: 対応する型や制約を実装すれば出る。
  - –: Python 固有、または FastAPI では通常出ない。

### 2.2 構造・欠損・モデル

| type | Python テンプレート | JSON テンプレート | ctx | 区分 |
|---|---|---|---|---|
| `missing` | Field required | | | ★ |
| `extra_forbidden` | Extra inputs are not permitted | | | ★ |
| `model_attributes_type` | Input should be a valid dictionary or object to extract fields from | Input should be an object | | ★（FastAPI のモデル型エラーは必ずこれ） |
| `model_type` | Input should be a valid dictionary or instance of {class_name} | Input should be an object | class_name | –（`from_attributes=False` のときだけ出る） |
| `dataclass_type` | Input should be a dictionary or an instance of {class_name} | Input should be an object | class_name | – |
| `dataclass_exact_type` | Input should be an instance of {class_name} | | class_name | – |
| `named_tuple_type` | Input should be a tuple, list, dictionary or an instance of {class_name} | Input should be an array or an object | class_name | – |
| `default_factory_not_called` | The default factory uses validated data, but at least one validation error occurred | | | – |
| `none_required` | Input should be None | Input should be null | | ☆ |
| `recursion_loop` | Recursion error - cyclic reference detected | | | ☆（入力値に循環参照がある場合） |
| `recursion_depth_exceeded` | Recursion error - maximum validation depth exceeded | | | – |
| `frozen_field` | Field is frozen | | | – |
| `frozen_instance` | Instance is frozen | | | – |
| `no_such_attribute` | Object has no attribute '{attribute}' | | attribute | – |
| `invalid_key` | Keys should be strings | | | – |
| `get_attribute_error` | Error extracting attribute: {error} | | error | – |
| `json_invalid` | Invalid JSON: {error} | | error | ☆（FastAPI 自身の `json_invalid` は msg が `"JSON decode error"` で別物。付録 A） |
| `json_type` | JSON input should be string, bytes or bytearray | | | – |
| `needs_python_object` | Cannot check \`{method_name}\` when validating from json, use a JsonOrPython validator instead | | method_name | – |

### 2.3 数値

| type | Python テンプレート | ctx | 区分 |
|---|---|---|---|
| `greater_than` | Input should be greater than {gt} | gt | ★ |
| `greater_than_equal` | Input should be greater than or equal to {ge} | ge | ★ |
| `less_than` | Input should be less than {lt} | lt | ★ |
| `less_than_equal` | Input should be less than or equal to {le} | le | ★ |
| `multiple_of` | Input should be a multiple of {multiple_of} | multiple_of | ★ |
| `finite_number` | Input should be a finite number | | ★ |
| `int_type` | Input should be a valid integer | | ★ |
| `int_parsing` | Input should be a valid integer, unable to parse string as an integer | | ★ |
| `int_parsing_size` | Unable to parse input string as an integer, exceeded maximum size | | ☆ |
| `int_from_float` | Input should be a valid integer, got a number with a fractional part | | ★ |
| `float_type` | Input should be a valid number | | ★ |
| `float_parsing` | Input should be a valid number, unable to parse string as a number | | ★ |
| `decimal_type` | Decimal input should be an integer, float, string or Decimal object | | ☆ |
| `decimal_parsing` | Input should be a valid decimal | | ☆ |
| `decimal_max_digits` | Decimal input should have no more than {max_digits} digit{expected_plural} in total | max_digits | ☆ |
| `decimal_max_places` | Decimal input should have no more than {decimal_places} decimal place{expected_plural} | decimal_places | ☆ |
| `decimal_whole_digits` | Decimal input should have no more than {whole_digits} digit{expected_plural} before the decimal point | whole_digits | ☆ |
| `fraction_type` | Fraction input should be an integer, float, string or Fraction object | | – |
| `fraction_parsing` | Input is not a valid fraction | | – |
| `complex_type` | Input should be a valid python complex object, a number, or a valid complex string following the rules at https://docs.python.org/3/library/functions.html#complex | | – |
| `complex_str_parsing` | Input should be a valid complex string following the rules at https://docs.python.org/3/library/functions.html#complex | | – |

### 2.4 bool・文字列・バイト列

| type | Python テンプレート | ctx | 区分 |
|---|---|---|---|
| `bool_type` | Input should be a valid boolean | | ★ |
| `bool_parsing` | Input should be a valid boolean, unable to interpret input | | ★ |
| `string_type` | Input should be a valid string | | ★ |
| `string_unicode` | Input should be a valid string, unable to parse raw data as a unicode string | | ☆ |
| `string_too_short` | String should have at least {min_length} character{expected_plural} | min_length | ★ |
| `string_too_long` | String should have at most {max_length} character{expected_plural} | max_length | ★ |
| `string_pattern_mismatch` | String should match pattern '{pattern}' | pattern | ★ |
| `string_not_ascii` | String should contain only ASCII characters | | – |
| `bytes_type` | Input should be a valid bytes | | ☆ |
| `bytes_too_short` | Data should have at least {min_length} byte{expected_plural} | min_length | ☆ |
| `bytes_too_long` | Data should have at most {max_length} byte{expected_plural} | max_length | ☆ |
| `bytes_invalid_encoding` | Data should be valid {encoding}: {encoding_error} | encoding, encoding_error | ☆（`val_json_bytes` が base64 / hex のときだけ出る） |

### 2.5 コレクション

| type | Python テンプレート | JSON テンプレート | ctx | 区分 |
|---|---|---|---|---|
| `list_type` | Input should be a valid list | Input should be a valid array | | ★ |
| `tuple_type` | Input should be a valid tuple | Input should be a valid array | | ☆ |
| `set_type` | Input should be a valid set | Input should be a valid array | | ☆ |
| `frozen_set_type` | Input should be a valid frozenset | Input should be a valid array | | – |
| `deque_type` | Input should be a valid deque | Input should be a valid array | | – |
| `iterable_type` | Input should be iterable | Input should be a valid array | | – |
| `iteration_error` | Error iterating over object, error: {error} | | error | – |
| `dict_type` | Input should be a valid dictionary | Input should be an object | | ★ |
| `frozen_dict_type` | Input should be a valid frozendict | Input should be an object | | – |
| `ordered_dict_type` | Input should be a valid OrderedDict | Input should be an object | | – |
| `counter_type` | Input should be a valid Counter | Input should be an object | | – |
| `mapping_type` | Input should be a valid mapping, error: {error} | | error | – |
| `set_item_not_hashable` | Set items should be hashable | | | – |
| `too_short` | {field_type} should have at least {min_length} item{expected_plural} after validation, not {actual_length} | | field_type, min_length, actual_length | ★ |
| `too_long` | {field_type} should have at most {max_length} item{expected_plural} after validation, not {actual_length} | | field_type, max_length, actual_length（null のとき文言は "more"） | ★ |

**`field_type` の値**（`core:src/validators/*.rs` の `length_check!` / `min_length_check!` / `max_length_check!` の引数）:
`"List"`, `"Tuple"`, `"Set"`, `"Frozenset"`, `"Dictionary"`, `"Deque"`, `"Counter"`, `"Frozendict"` ほか。

### 2.6 列挙・リテラル・union

| type | Python テンプレート | ctx | 区分 |
|---|---|---|---|
| `enum` | Input should be {expected} | expected | ★ |
| `literal_error` | Input should be {expected} | expected | ★ |
| `union_tag_invalid` | Input tag '{tag}' found using {discriminator} does not match any of the expected tags: {expected_tags} | discriminator, tag, expected_tags | ☆（判別 union） |
| `union_tag_not_found` | Unable to extract tag using discriminator {discriminator} | discriminator | ☆ |
| `missing_sentinel_error` | Input should be the 'MISSING' sentinel | | – |
| `ellipsis_error` | Input should be the 'Ellipsis' literal | | – |

### 2.7 日時

| type | Python テンプレート | JSON テンプレート | ctx | 区分 |
|---|---|---|---|---|
| `datetime_type` | Input should be a valid datetime | | | ★ |
| `datetime_parsing` | Input should be a valid datetime, {error} | | error | ☆ |
| `datetime_from_date_parsing` | Input should be a valid datetime or date, {error} | | error | ★（文字列の datetime エラーはほぼこれになる。§3.6） |
| `datetime_object_invalid` | Invalid datetime object, got {error} | | error | – |
| `datetime_past` | Input should be in the past | | | – |
| `datetime_future` | Input should be in the future | | | – |
| `date_type` | Input should be a valid date | | | ★ |
| `date_parsing` | Input should be a valid date in the format YYYY-MM-DD, {error} | | error | ☆（年 0 のときだけ出る。§3.7） |
| `date_from_datetime_parsing` | Input should be a valid date or datetime, {error} | | error | ★ |
| `date_from_datetime_inexact` | Datetimes provided to dates should have zero time - e.g. be exact dates | | | ★ |
| `date_past` | Date should be in the past | | | – |
| `date_future` | Date should be in the future | | | – |
| `time_type` | Input should be a valid time | | | ★ |
| `time_parsing` | Input should be in a valid time format, {error} | | error | ★ |
| `time_delta_type` | Input should be a valid timedelta | Input should be a valid duration | | ★ |
| `time_delta_parsing` | Input should be a valid timedelta, {error} | Input should be a valid duration, {error} | error | ★ |
| `timezone_naive` | Input should not have timezone info | | | – |
| `timezone_aware` | Input should have timezone info | | | – |
| `timezone_offset` | Timezone offset of {tz_expected} required, got {tz_actual} | | tz_expected, tz_actual | – |

### 2.8 UUID・URL・関数・その他

| type | Python テンプレート | JSON テンプレート | ctx | 区分 |
|---|---|---|---|---|
| `uuid_type` | UUID input should be a string, bytes or UUID object | | | ★ |
| `uuid_parsing` | Input should be a valid UUID, {error} | | error | ★ |
| `uuid_version` | UUID version {expected_version} expected | | expected_version | ☆ |
| `url_type` | URL input should be a string or URL | | | ☆ |
| `url_parsing` | Input should be a valid URL, {error} | | error | ☆ |
| `url_syntax_violation` | Input violated strict URL syntax rules, {error} | | error | –（strict のときだけ） |
| `url_too_long` | URL should have at most {max_length} character{expected_plural} | | max_length | ☆ |
| `url_scheme` | URL scheme should be {expected_schemes} | | expected_schemes | ☆ |
| `value_error` | Value error, {error} | | error | ★（Go の `Validate() error`。P1-06） |
| `assertion_error` | Assertion failed, {error} | | error | – |
| `is_instance_of` | Input should be an instance of {class} | | class | – |
| `is_subclass_of` | Input should be a subclass of {class} | | class | – |
| `callable_type` | Input should be callable | | | – |
| `arguments_type` | Arguments must be a tuple, list or a dictionary | Arguments must be an array or an object | | – |
| `missing_argument` | Missing required argument | | | – |
| `unexpected_keyword_argument` | Unexpected keyword argument | | | – |
| `missing_keyword_only_argument` | Missing required keyword only argument | | | – |
| `unexpected_positional_argument` | Unexpected positional argument | | | – |
| `missing_positional_only_argument` | Missing required positional only argument | | | – |
| `multiple_argument_values` | Got multiple values for argument | | | – |

**カスタムエラー**（`CustomError`）は `list_all_errors` に含まれない。

- `type` と msg テンプレートは利用者が決める。
- ctx はそのまま出る。
- 例: `PydanticCustomError("my_err", "bad {x}", {"x": 5})` → `{"type":"my_err","msg":"bad 5","ctx":{"x":5}}` [VERIFIED]。

### 2.9 pydantic の Python 層が出すエラー（`types.rs` の外）

| type | msg | 出典 |
|---|---|---|
| `ip_v4_address` | Input is not a valid IPv4 address | `py:_internal/_validators.py` |
| `ip_v6_address` | Input is not a valid IPv6 address | 同上 |
| `ip_v4_network` | Input is not a valid IPv4 network | 同上 |
| `ip_v6_network` | Input is not a valid IPv6 network | 同上 |
| `ip_v4_interface` | Input is not a valid IPv4 interface | 同上 |
| `ip_v6_interface` | Input is not a valid IPv6 interface | 同上 |
| `ip_any_address` | value is not a valid IPv4 or IPv6 address | `py:networks.py` |
| `ip_any_network` | value is not a valid IPv4 or IPv6 network | 同上 |
| `ip_any_interface` | value is not a valid IPv4 or IPv6 interface | 同上 |
| `value_error`（EmailStr） | value is not a valid email address: {reason} | `py:networks.py:validate_email`。reason の文言は email-validator ライブラリが出す（要確認） |

いずれも ctx はない（EmailStr だけは `reason` を持つ）[VERIFIED: IP 系]。

---

## 3. lax モードの型変換規則

### 3.0 前提

- FastAPI は strict を使わない。入力は §0.2 の Python 値である。
- 以下の表で「str」と書いた行は、query などの文字列と、JSON の文字列値の両方に当てはまる。
- **exactness**（exact > strict > lax）は union の候補選択でだけ意味を持つ（§3.16）。
- 原典:
  - `core:src/input/input_python.rs`（`impl Input for Bound<PyAny>`）
  - `core:src/input/shared.rs`
  - `core:src/input/datetime.rs`
  - `core:src/validators/*.rs`
- すべての例は [VERIFIED]。

### 3.1 bool（`input_python.rs:validate_bool`、`shared.rs:str_as_bool` / `int_as_bool`）

| 入力 | 結果 |
|---|---|
| bool | そのまま |
| str（bytes は UTF-8 として同じ扱い） | 完全一致した場合だけ受理する。前後の空白は許さない。<br>・false: `"0"`, `f`, `n`, `no`, `off`, `false`<br>・true: `"1"`, `t`, `y`, `on`, `yes`, `true`<br>・`0` / `1` 以外は ASCII の大文字小文字を区別しない（`TrUe` は可）<br>・それ以外は `bool_parsing`（`""`, `" true"`, `"yes "`, `"2"`, `"1.0"`, `"null"`, `"None"` など） |
| int | 0 → False、1 → True、それ以外（2, -1）は `bool_parsing` |
| float | 整数値なら int と同じ規則（0.0 / 1.0 は可、2.0 は `bool_parsing`）。小数部がある値（1.5）、inf、nan は `bool_type` |
| None / list / dict | `bool_type` |

### 3.2 int（`input_python.rs:validate_int`、`shared.rs:str_as_int` / `clean_int_str` / `strip_leading_zeros` / `strip_underscores` / `float_as_int`）

| 入力 | 結果 |
|---|---|
| int | そのまま。**Python の int は任意精度**なので、`"99999999999999999999"` も受理する |
| bool | True → 1、False → 0（lax） |
| float | inf / nan → `finite_number`<br>小数部あり → `int_from_float`<br>i64 の範囲外（両端を含まない） → `int_parsing_size`（例: `1e20`）<br>それ以外 → 整数 |
| str | 下のアルゴリズムで変換する |
| None / list / dict | `int_type` |

**文字列のアルゴリズム**:

1. **jiter の `NumberInt::try_from` で読む。**
   - 範囲外（4300 桁超）なら `int_parsing_size` にする。4300 桁は可、4301 桁は `int_parsing_size` [VERIFIED]。
   - jiter が受理する正確な文法は要確認（jiter は未読）。
2. **失敗したら `clean_int_str` で整形する。**
   1. 前後の空白を除く（Rust の `str::trim` なので Unicode の White_Space が対象。`"\t1\n"` は可）。
   2. 先頭の `+` を 1 つまで除く。直後が `-` なら失敗。
   3. 先頭の `-` を覚えて外す。直後が `-` か `+` なら失敗。
   4. 先頭の 0 を除く。0 の並びの中の `_` も除く（`"0_1"` は可）。先頭が数字でも `-` でもなければ失敗。
   5. `.` があり、小数部が空でなく全部 `0` なら小数部を落とす（`"1.0"`, `"1.00"`, `"00.0"`, `"-1.0"`, `"1_000.0"` は可。`"1."`, `"1.10"`, `"1.5"` は不可）。
   6. `_` を除く。数字の間に 1 個ずつある場合だけ許す（先頭・末尾の `_` や `__` があれば失敗）。
   7. 何も変わらなければ失敗。
3. **整形後の文字列をもう一度パースする。** 失敗したら `int_parsing`。

**受理する例**: `" 1 "`, `"+1"`, `"-0"`, `"01"`, `"-01"`, `"1_000"`, `"1.0"`, `"9223372036854775808"`（任意精度）。

**`int_parsing` になる例**: `"1e3"`, `"0x10"`, `"0b1"`, `"1 000"`, `"inf"`, `"nan"`, `""`, `"+-1"`, `"--1"`, `"1__0"`, `"_1"`, `"1_"`, `"٣"`（ASCII 以外の数字）。

**Go への注意**: Go の固定長整数で範囲外になる値には、pydantic に対応する挙動がない（報告の decisions_needed D1）。

### 3.3 float（`input_python.rs:validate_float`、`shared.rs:str_as_float`）

| 入力 | 結果 |
|---|---|
| float | そのまま |
| int | float に変換する |
| bool | 1.0 / 0.0（lax） |
| str | 下の規則で変換する |
| None / list / dict | `float_type` |

**文字列の規則**:

- **パース**: `str.trim().parse::<f64>()`（Rust）で読む。文法は次のとおり。
  - `[+-]? ( digits ["." digits?] | "." digits ) ([eE][+-]?digits)?`
  - または `inf` / `infinity` / `nan`（ASCII の大文字小文字を区別しない。符号を付けてよい）
- **受理する例**: `"1."`, `".5"`, `"1E3"`, `"+inf"`, `"-Infinity"`, `"nAn"`, `" 1"`（NBSP も trim の対象）。
- **オーバーフロー**: `"1e400"` は **inf として受理する**。
- **`_` の扱い**: 失敗したら、`_` を除いて再試行する（規則は §3.2 の 6 と同じ）。再試行はトリム前の文字列に対して行うので、`" 1_0"` と `"1_0 "` は失敗する。`"1_000.5"` は可。
- **`float_parsing` になる例**: `"0x1p3"`, `"1,5"`, `"."`, `"1e"`, `"e5"`, `""`。
- **inf / nan**: `allow_inf_nan` の既定は float で True なので、inf / nan は通る。False なら `finite_number`。
- **Go の `strconv.ParseFloat` との差**:
  - 16 進浮動小数点を受理してしまう。
  - `_` の扱いが異なる。
  - `1e400` で ErrRange を返す。
  - そのまま使えないので、上の規則に合わせた前処理が必要である。

### 3.4 str（`input_python.rs:validate_str`）

| 入力 | 結果 |
|---|---|
| str | そのまま。トリムしない |
| bytes / bytearray | UTF-8 でデコードする。失敗したら `string_unicode` |
| Enum のメンバー | 値の `str()`（Python 固有） |
| int / float / bool / None / list / dict | `string_type`（`coerce_numbers_to_str` は既定で False） |

- 長さは Unicode のコードポイント数で数える（`validators/string.rs:StrConstrainedValidator::validate` の `chars().count()`）。Go では `utf8.RuneCountInString` に当たる。

### 3.5 bytes（`input_python.rs:validate_bytes`）

| 入力 | 結果 |
|---|---|
| bytes | そのまま |
| str | UTF-8 のバイト列にする（`val_json_bytes='utf8'` が既定。base64 / hex の設定時に不正なら `bytes_invalid_encoding`） |
| bytearray | bytes にする |
| それ以外 | `bytes_type` |

- 長さはバイト数で数える。

### 3.6 datetime

原典:
- `input_python.rs:validate_datetime`
- `input/datetime.rs:bytes_as_datetime` / `int_as_datetime` / `float_as_datetime`
- `validators/datetime.rs:DateTimeValidator::validate` / `datetime_from_date`
- speedate `DateTime::parse_bytes_with_config`

| 入力 | 結果 |
|---|---|
| datetime | そのまま |
| str / bytes | speedate でパースする（下記） |
| bool | `datetime_type` |
| int | Unix タイムスタンプとして扱う。\|v\| > 2e10 ならミリ秒、それ以外は秒（`val_temporal_unit='infer'`。speedate `MS_WATERSHED`）。結果は **UTC の aware**（`+00:00`）になる |
| float | 同上。小数部はマイクロ秒に丸める。NaN は `datetime_parsing` で "NaN values not permitted" |
| date | その日の 0 時（naive） |
| None / list / dict | `datetime_type` |

**文字列の書式**（speedate の `DateTime::parse_bytes_rfc3339_with_config`、`Time::parse_bytes_offset`、`PureTime::parse`）:

- **全体の形**: `YYYY-MM-DD` + 区切り + `HH:MM` + [`:SS` [小数部]] + [タイムゾーン]。
  - 日付部は 4-2-2 桁の数字を `-` でつなぐ。
  - 区切りは `T` / `t` / 空白 / `_` のいずれか。
  - 小数部の区切りは `.` か `,`。
- **値の範囲**:
  - 月は 1–12、日は月ごとの上限まで（グレゴリオ暦のうるう年を考慮）。
  - 時は 0–23、分は 0–59、秒は 0–59（うるう秒は不可）。
- **小数部**:
  - 1 桁以上必要。0 桁なら "second fraction digits missing after \`.\`"（ただし下のフォールバックで別のエラーに置き換わる）。
  - 7 桁目以降は切り捨てる（`microseconds_precision` の既定は `"truncate"`。`validators/datetime.rs:extract_microseconds_precision`）。
- **タイムゾーン**:
  - `Z` / `z` は UTC。
  - それ以外は、符号（`+` / `-` / U+2212）+ `HH` + (`:MM` | `MM`)。
  - `+HH` だけの形はエラー。分が 60 以上、または \|offset\| が 24 時間以上もエラー。
  - タイムゾーンがなければ naive、あれば固定オフセットになる。
- **末尾**: 余分な文字があればエラー。
- **年 0**: パースは通るが、変換時に `datetime_parsing` "year 0 is out of range" になる（`EitherDateTime::try_into_py`）。
- **数値文字列**: RFC 3339 として読めず、文字列全体が整数（符号可）か小数（`"1700000000.5"`）なら、タイムスタンプとして扱う（`float_parse_bytes`）。`"1e3"` は数値扱いにならない。
- **タイムスタンプの範囲**: 0000-01-01 から 9999-12-31 の外は "dates before 0000 / after 9999 ..." になる。年 0 は上の規則で弾かれる。speedate の doc コメントには 1600 年を下限とする記述があり、実装と食い違う（要確認）。

**エラー型の決まり方**（lax）:

1. **datetime のパースが行エラーで失敗したら、`datetime_from_date` にフォールバックする。** 入力を date として解釈し直す（§3.7 の date パーサ。数値文字列は「0 時ちょうどのタイムスタンプ」だけ通る）。
   - date として成功したら、0 時の naive datetime を返す（`"2032-04-23"` → `2032-04-23T00:00:00`）。
   - date が `date_parsing` で失敗したら、エラーを **`datetime_from_date_parsing`** に付け替える。**ctx.error と msg には date パーサの文言が入る。**
   - それ以外の失敗（入力が文字列でない場合の `date_type` など）では、元の datetime のエラーを返す。
2. **結果として、文字列入力のエラーはほぼ `datetime_from_date_parsing` になる。** `datetime_parsing` が出るのは、数値入力の範囲外・NaN と、年 0 の場合である。

| 入力（str） | 結果 |
|---|---|
| `2032-04-23T10:20:30` | naive |
| `2032-04-23t10:20:30z` | UTC |
| `2032-04-23_10:20` | 10:20:00 |
| `...T10:20:30.123456789` | .123456（切り捨て） |
| `...T10:20:30,5` | .5 |
| `...T10:20:30+0530` / `−05:00` | 固定オフセット |
| `2032-04-23` | 0 時 |
| `1700000000` / `1700000000.5` | UTC のタイムスタンプ |
| `20000000001` | ミリ秒として 1970-08-20T11:33:20.001Z |
| `...T25:00`, `...T10:61`, `...+05`, `...+24:00`, `...T`, `...T10`, `...T10:20:30.` | `datetime_from_date_parsing`: unexpected extra characters at the end of the input |
| `2032-13-01T00:00` | `datetime_from_date_parsing`: month value is outside expected range of 1-12 |
| `2032/04/23T10:20` | `datetime_from_date_parsing`: invalid date separator, expected \`-\` |
| `abc`, `""`, `1e3` | `datetime_from_date_parsing`: input is too short |
| `0000-01-01T00:00` | `datetime_parsing`: year 0 is out of range |

数値入力の場合は次のとおり。

| 入力 | 結果 |
|---|---|
| `1e20`（float） | `datetime_parsing`: dates after 9999 are not supported as unix timestamps |
| `nan` | `datetime_parsing`: NaN values not permitted |

### 3.7 date

原典:
- `input_python.rs:validate_date`
- `input/datetime.rs:bytes_as_date`
- `validators/date.rs:DateValidator::validate` / `date_from_datetime`
- speedate `Date::parse_bytes_with_config` / `Date::from_timestamp`

| 入力 | 結果 |
|---|---|
| date | そのまま |
| datetime | 直接は `date_type` になり、フォールバックへ進む。時刻が 0 なら date、そうでなければ `date_from_datetime_inexact` |
| str / bytes | `YYYY-MM-DD` ちょうど（10 バイト。末尾に文字があれば不可）。整数文字列ならタイムスタンプとして扱い、0 時ちょうどである必要がある（`require_exact`） |
| int / float | 直接は `date_type` になり、フォールバックで datetime（タイムスタンプ）として読む。0 時ちょうどなら date、そうでなければ `date_from_datetime_inexact` |
| bool / None / list / dict | `date_type` |

**エラー型の決まり方**:

- **date のパースが失敗したら、datetime としてパースし直す。**
  - 成功したら、時刻が 0 か調べる。タイムゾーンは無視するので `2032-04-23T00:00:00Z` は可。0 でなければ `date_from_datetime_inexact`。
  - `datetime_parsing` で失敗したら **`date_from_datetime_parsing`** に付け替える。**文言は datetime パーサのもの**である。
  - それ以外は元の date のエラーを返す。
- **`date_parsing` が直接出るのは年 0 のときだけ**（`"0000-01-01"` → "year 0 is out of range"）。

| 入力 | 結果 |
|---|---|
| `2032-04-23T00:00:00`, `2032-04-23 00:00` | 可 |
| `2032-04-23T10:20:30` | `date_from_datetime_inexact` |
| `2032-4-23` | `date_from_datetime_parsing`: input is too short |
| `2032-04-23x` | `date_from_datetime_parsing`: invalid datetime separator, expected \`T\`, \`t\`, \`_\` or space |
| `2032-02-30` | `date_from_datetime_parsing`: day value is outside expected range |
| `1699920000`（str でも int でも） | 2023-11-14 |
| `1700000000` | `date_from_datetime_inexact` |

### 3.8 time（`input_python.rs:validate_time`、`input/datetime.rs:bytes_as_time` / `int_as_time` / `float_as_time`、speedate `Time::parse_bytes_with_config`）

| 入力 | 結果 |
|---|---|
| time | そのまま |
| str / bytes | `HH:MM[:SS[.frac]][tz]`。規則は datetime の時刻部と同じ。数値文字列のフォールバックはない（`"3600"` → `time_parsing` "input is too short"） |
| bool | `time_type` |
| int | 0 時からの秒数（0–86399）。**tz は UTC**（`3600` → `01:00:00+00:00`）<br>負の値 → "time in seconds should be positive"<br>86400 以上 → "numeric times may not exceed 86,399 seconds" |
| float | 同上。小数部はマイクロ秒になる。NaN → "NaN values not permitted" |
| None / list / dict | `time_type` |

- フォールバックはない。エラーは `time_parsing` か `time_type` になる。
- 文字列の例: `"1:20"`, `"10:2"`, `"abc"`, `""` → "input is too short"。`"24:00"` → "hour value is outside expected range of 0-23"。

### 3.9 timedelta（`input_python.rs:validate_timedelta`、`input/datetime.rs:bytes_as_timedelta` / `int_as_duration` / `float_as_duration`、speedate `Duration::parse_bytes_with_config`）

| 入力 | 結果 |
|---|---|
| timedelta | そのまま |
| str / bytes | speedate の書式（下記） |
| int（**bool を含む**） | 秒数として扱う（True → 1 秒）。日数が u32 を超えたら "durations may not exceed 999,999,999 days" |
| float | 秒数。小数部はマイクロ秒になる。NaN → "NaN values not permitted" |
| None / list / dict | `time_delta_type` |

**文字列の書式**:

- **符号**: 先頭に `+` / `-` を 1 つ付けてよい。全体に掛かる。
- **ISO 8601 形式**（`P` で始まる。単位は大文字のみ）:
  - 日付部の単位: `Y`（365 日）、`M`（30 日）、`W`（7 日）、`D`。
  - `T` のあとの単位: `H`、`M`、`S`。
  - 小数は最後の要素にだけ付けられる（"quantity fraction invalid in duration"）。
  - **同じ単位を繰り返すと加算する**（`P1DT1H1H` は 1 日 2 時間）。
  - `T` が 2 回出たら "\`t\` character repeated in duration"。
  - `P` だけ、`PT` だけなら "input is too short"。
  - 日付部に時刻の単位、または時刻部に日付の単位があれば "quantity invalid in date/time part of duration"。
- **日数 + 時刻の形式**: `N[ ]d[ay[s]][,][ ]HH:MM[:SS[.ffffff]]`（`"1 day"`, `"2 days, 01:02:03"`, `"1d"`）。
  - 入力に `d` / `D` を含むか、長さが 5 未満なら、この形式として読む（`is_duration_date_format`）。
- **時刻だけの形式**: `HH:MM[:SS[.ffffff]]`。HH は 10 桁までの任意の数で、24 以上は日に繰り上げる（`"100:00:00"` は 4 日 4 時間）。
- **数値だけの文字列は秒にならない。**
  - `"3600"` → '"day" identifier in duration not correctly formatted'
  - `"3600.5"` → "invalid character in hour"
  - `"abc"` → "invalid digit in duration"

### 3.10 speedate のエラー文言（ctx.error）

speedate 0.18.0 の `src/lib.rs:ParseError` の doc コメントを `get_documentation()` で取り出したものが、そのまま ctx.error になる。

| バリアント | 文言 |
|---|---|
| TooShort | input is too short |
| ExtraCharacters | unexpected extra characters at the end of the input |
| InvalidCharDateTimeSep | invalid datetime separator, expected \`T\`, \`t\`, \`_\` or space |
| InvalidCharDateSep | invalid date separator, expected \`-\` |
| DateNotExact | Timestamp is not an exact date |
| InvalidCharYear / Month / Day | invalid character in year / month / day |
| InvalidCharTimeSep | invalid time separator, expected \`:\` |
| InvalidCharHour / Minute / Second | invalid character in hour / minute / second |
| InvalidCharSecondFraction | invalid character in second fraction |
| InvalidCharTzSign | invalid timezone sign |
| InvalidCharTzHour / TzMinute | invalid timezone hour / invalid timezone minute |
| OutOfRangeTzMinute | timezone minute value is outside expected range of 0-59 |
| OutOfRangeTz | timezone offset must be less than 24 hours |
| TzRequired | timezone is required to adjust to a new timezone |
| SystemTimeError | Error getting system time |
| OutOfRangeMonth | month value is outside expected range of 1-12 |
| OutOfRangeDay | day value is outside expected range |
| OutOfRangeHour | hour value is outside expected range of 0-23 |
| OutOfRangeMinute | minute value is outside expected range of 0-59 |
| OutOfRangeSecond | second value is outside expected range of 0-59 |
| SecondFractionTooLong | second fraction value is more than 6 digits long |
| SecondFractionMissing | second fraction digits missing after \`.\` |
| MillisecondFractionTooLong | millisecond fraction value is more than 3 digits long |
| DurationInvalidNumber | invalid digit in duration |
| DurationTRepeated | \`t\` character repeated in duration |
| DurationInvalidFraction | quantity fraction invalid in duration |
| DurationInvalidTimeUnit | quantity invalid in time part of duration |
| DurationInvalidDateUnit | quantity invalid in date part of duration |
| DurationInvalidDays | "day" identifier in duration not correctly formatted |
| DurationValueTooLarge | a numeric value in the duration is too large |
| DurationHourValueTooLarge | durations may not exceed 999,999,999 hours |
| DurationDaysTooLarge | durations may not exceed 999,999,999 days |
| DateTooSmall | dates before 0000 are not supported as unix timestamps |
| DateTooLarge | dates after 9999 are not supported as unix timestamps |
| TimeTooLarge | numeric times may not exceed 86,399 seconds |

pydantic-core が自前で出す文言もある（`core:src/input/datetime.rs`）。

- "year 0 is out of range"
- "NaN values not permitted"
- "time in seconds should be positive"

### 3.11 UUID（`core:src/validators/uuid.rs:UuidValidator::get_uuid`、uuid crate 1.23.4 `Uuid::parse_str`、`src/error.rs:InvalidUuid::into_err`）

**受理する入力**:

- **str**: strict な str だけ。トリムしない。次の 4 形式を受理し、16 進数は大文字小文字を区別しない。
  - 32 桁（simple）
  - 36 文字の 8-4-4-4-12（hyphenated）
  - 38 文字の `{...}`（braced）
  - 45 文字の `urn:uuid:` + hyphenated
- **bytes**: まず UTF-8 文字列として解釈し、だめなら 16 バイトの生値として読む。
- **それ以外**: `uuid_type`。

**失敗時の文言**（`into_err` の分類アルゴリズム）:

1. 長さが 0、または 45 を超える → "invalid length: found {len}"。
2. 範囲を決める。
   - 先頭が `{` で末尾が `}` なら、その内側。
   - 先頭が `urn:uuid:` なら、その後ろ。
   - それ以外は全体。
3. 範囲内を 1 文字ずつ走査する。
   - 16 進数字は可。
   - `-` は形式を hyphenated とみなし、最初の 4 個の位置を記録して数える。
   - それ以外の文字 → "invalid character: found \`{c}\` at {全体でのバイト位置}"。
4. `-` が 1 つもない → "invalid length: found {全体の長さ}"。
5. `-` の数が 4 でない → "invalid group count: expected 5, found {数+1}"。
6. 長さの合わないグループを先頭から探す → "invalid group length in group {i}: expected {8,4,4,4,12 のいずれか}, found {len}"。
   - 最後のグループ（4）の長さは「全体の長さ − 24」で計算する。braced / urn では範囲の外も数えてしまう（要確認）。
7. バージョンの指定（UUID1〜UUID8 型）と合わない → `uuid_version`。

**例** [VERIFIED]:

| 入力 | 文言 |
|---|---|
| `""` | invalid length: found 0 |
| `"x"` | invalid character: found \`x\` at 0 |
| 35 文字の hyphenated | invalid group length in group 4: expected 12, found 11 |
| `-` が 3 個 | invalid group count: expected 5, found 4 |

### 3.12 Decimal（参考。`input_python.rs:validate_decimal`、`core:src/validators/decimal.rs`）

| 入力 | 結果 |
|---|---|
| str / int | Python の `Decimal(str)` で変換する（前後の空白と `_` を許す） |
| float | `Decimal(str(float))` |
| bool | `decimal_type` |
| 不正な文字列 | `decimal_parsing` |
| `"inf"` / `"nan"` | パースは通るが、`allow_inf_nan` の既定が Decimal では False なので `finite_number` |

- **検査順**: finite → `max_digits` → `decimal_places` → `whole_digits` → `multiple_of` → le → lt → ge → gt。
- **桁数の数え方**: 小数部の末尾の 0 は数えない（正規化後の桁数でも判定する）。
- Go の標準ライブラリには decimal 型がない。対応するかどうかは P1-02 の範囲で判断する。

### 3.13 Enum と Literal

**Enum**（`core:src/validators/enum_.rs`）。enum の値の型で検証器が変わる。

| 種別 | 照合の規則 |
|---|---|
| `str` を継承する enum | `validate_str` で照合する。文字列の完全一致で、大文字小文字を区別する |
| `int` を継承する enum | lax の int として照合する（`"1"`, `1.0`, `True` も可） |
| `float` を継承する enum | lax の float として照合する（`"1.5"` も可） |
| 素の Enum | 値で完全一致を探す。見つからない場合、入力が str なら str として、int / float なら int として照合し直す |

- 失敗したら `enum`。ctx は `expected`。

**Literal**（`core:src/validators/literal.rs:LiteralValidator`）:

- 値で照合し、型を区別する。`Literal[1]` は `"1"` を拒否する。`Literal["a"]` は `1` を拒否する。
- `True` は `1` と hash が等しいので一致する [VERIFIED]。
- 失敗したら `literal_error`。

**`expected` の書式**（`literal.rs:expected_repr`）:

- 各値の Python `repr` を `", "` でつなぎ、最後の区切りだけ `" or "` にする。
  - 例: `'red' or 'green'`、`1 or 2`、`1 or 'b'`、`'x'`（1 個のとき）、`'a', 1 or None`。
- `repr` は Python の規則に従う。
  - 文字列は単引用符で囲む。中に `'` があり `"` がなければ二重引用符で囲む。
  - バックスラッシュはエスケープする。
  - 例: `"it's", 'say "hi"', 'a\\b', None or True` [VERIFIED]。
- Go 側に Python の `repr` 相当の関数が必要になる。

### 3.14 list / tuple / set / dict（`input_python.rs:validate_list` / `extract_sequence_iterable`、`core:src/validators/list.rs` / `tuple.rs` / `set.rs` / `dict.rs`）

**list**:

- list は要素を検証する。
- lax では tuple / set / frozenset / dict_keys / dict_values / ジェネレータも受理する。
- str / bytes / dict / Mapping / None / 数値は `list_type`。
- JSON 由来の値で list になるのは配列だけである。

**tuple**:

- 可変長（`tuple[int, ...]`）は list と同じ扱い。
- 固定長（`tuple[int, str]`）は次のとおり。
  - 足りない位置は loc `(i,)` の `missing`。
  - 多すぎれば `too_long`（field_type `"Tuple"`、`actual_length` は実際の長さ）[VERIFIED]。

**set**:

- 重複を除く。
- 反復できない値は `set_type`。
- `max_length` を超えたら `too_long` で、`actual_length` は **null**（文言は "not more"）。

**dict**:

- dict / Mapping は受理する。それ以外（キーと値のペアの list を含む）は `dict_type`。
- キーを先に検証する。キーのエラーは loc `(key, "[key]")`、値のエラーは loc `(key,)`。
- `max_length` を超えたら `too_long` で `actual_length` は **null**。`min_length` を下回ったら `too_short` で `actual_length` は実際の長さ [VERIFIED]。

**長さと要素エラーの優先関係**は §1.4 を参照。

### 3.15 モデル（`core:src/validators/model.rs` / `model_fields.rs`、`input_python.rs:validate_model_fields`）

- **`from_attributes=True`（FastAPI）の場合**:
  - dict は受理する。lax では Mapping も受理する。
  - 任意のオブジェクトは属性から読む。ただし builtins / datetime / collections モジュールの型は除く（`from_attributes_applicable`）。
  - 上のいずれでもなければ `model_attributes_type`。
- **欠損フィールド**: loc `(alias,)` の `missing`。input は dict 全体。
- **余分なキー**:
  - `ignore`（既定）なら捨てる。
  - `forbid` ならキーごとに `extra_forbidden`（input はそのキーの値）。
  - `allow` なら保持する。
- **フィールドの検索**: alias（`validation_alias`）で探す。

### 3.16 Optional / Union（`core:src/validators/nullable.rs`、`core:src/validators/union.rs:UnionValidator::validate_smart`）

- **Optional**: `Optional[T]` / `T | None` は nullable になる。None はそのまま通す。それ以外は T で検証し、エラーにラベルは付けない。
- **smart モードの選び方**:
  - 全候補を lax で順に検証する。
  - 結果が **exact** で fields-set を持たない候補が出たら、即座にそれを返す。
  - そうでなければ、(fields_set_count, exactness) が最良の候補を選ぶ。同点なら先の候補。
  - 例 [VERIFIED]:
    - `Union[int, str]` に `"1"` → `"1"`（str が exact）。
    - `Union[int, float]` に `"1"` → `1`（どちらも lax なので先の int）。
- **全候補が失敗した場合**:
  - 各候補のエラーを候補順に並べる。
  - loc にラベルを付ける。ラベルは `choice.get_name()`（例: `'int'`, `'str'`, `'float'`, `'list[int]'`、モデルならクラス名）か、`Tag` の値である。
  - 例: `('alt', 'Item')` と `('alt', 'int')` [VERIFIED]。
  - 制約付きの型のラベル（`constrained-str` など）は要確認。
- **判別 union**: tagged-union になり、`union_tag_invalid` / `union_tag_not_found` を出す（未実測。要確認）。

### 3.17 URL と IP アドレス（参考。`core:src/validators/url.rs:parse_url`、url crate 2.5.8 `src/parser.rs:ParseError`）

**URL**:

- 空文字列は `url_parsing` "input is empty"（pydantic-core が出す文言）。
- それ以外の `url_parsing` の文言は url crate が出す。
  - empty host
  - invalid international domain name
  - invalid port number
  - invalid IPv4 address
  - invalid IPv6 address
  - invalid domain character
  - relative URL without a base
  - relative URL with a cannot-be-a-base base
  - a cannot-be-a-base URL doesn’t have a host to set
  - URLs more than 4 GB are not supported
- `HttpUrl` は次の制約を持つ。
  - scheme の違反は `url_scheme`（ctx `expected_schemes` は `'http' or 'https'`）。
  - `max_length` は 2083（`url_too_long`）。
- [VERIFIED]

**IP アドレス**:

- エラーは §2.9 の Python 層のカスタムエラーになる。
- Python の `IPv4Address` は int も受理する（`1` → `0.0.0.1`）。

### 3.18 制約の検査順序（P1-05）

| 対象 | 原典 | 順序と規則 |
|---|---|---|
| int | `core:src/validators/int.rs:ConstrainedIntValidator::validate` | `multiple_of` → le → lt → ge → gt。`multiple_of` は剰余が 0 かどうかを正確に判定する |
| float | `core:src/validators/float.rs:ConstrainedFloatValidator::validate` | `allow_inf_nan`（`finite_number`）→ `multiple_of` → le → lt → ge → gt。<br>・`multiple_of` の判定: `\|x − round(x/m)·m\| > 1e-9` ならエラー<br>・比較は `partial_cmp` なので、NaN はどの比較制約にも違反する |
| str | `core:src/validators/string.rs:StrConstrainedValidator::validate` | `strip_whitespace` → `ascii_only` → `min_length` → `max_length` → `pattern` → `to_lower` / `to_upper` |
| bytes | `core:src/validators/bytes.rs:BytesConstrainedValidator` | `min_length` → `max_length`（バイト数） |
| date / datetime | `core:src/validators/date.rs` / `datetime.rs` | le → lt → ge → gt（ctx は文字列） |
| list / set / dict | §1.4、§3.14 | |

**`pattern` の詳細**:

- **照合**: Rust の `regex` crate（既定のエンジン `rust-regex`）の `is_match` で照合する。**探索なので位置を固定しない**（`"\d"` は `"a1"` に一致する [VERIFIED]）。
- **エンジンの切り替え**: config の `regex_engine='python-re'` で Python の `re.search` に切り替わる。
- **コンパイルの失敗**: スキーマ構築時のエラーになる。フォールバックはない（`string.rs:Pattern::compile`）。
- **Go の RE2 との差**:
  - Rust `regex` の `\d` / `\w` / `\s` は Unicode を対象にするが、Go RE2 は ASCII だけを対象にする。
  - 例: pydantic は `^\d+$` で `"٣"` を受理するが、Go は拒否する。
  - 扱いは報告の decisions_needed D4。

**構築時の検査**: 制約値の型が合わない場合（int フィールドに `gt=0.5` など）、pydantic はスキーマ構築時に失敗する（"'gt' must be coercible to an integer"）[VERIFIED]。Go では `Build()` エラーに当たる。

### 3.19 JSON モード（`validate_json`）との違い（参考）

FastAPI は JSON モードを使わない。JSON モードで変わるのは主に msg のテンプレート（§2 の JSON 列）である。

- `none_required` → null
- 配列系（`list_type` など）→ "Input should be a valid array"
- オブジェクト系（`dict_type` など）→ "Input should be an object"
- `time_delta_*` → "duration"

**Go で JSON 用テンプレートを使ってはいけない。**

---

## 4. JSON Schema の生成規則

### 4.0 FastAPI での生成の流れ（P1-07 の golden に効く）

**pydantic 側**（`fa:_compat/v2.py:get_definitions`、`py:json_schema.py:GenerateJsonSchema.generate_definitions`）:

1. **入力を集める。**
   - FastAPI は全ルートの ModelField を集める。リクエスト側は `mode="validation"`、レスポンス側は `mode="serialization"` にする。
   - 平坦化したモデル一覧を足す。
2. **生成器は 1 つだけ使う。**
   - `GenerateJsonSchema(ref_template="#/components/schemas/{model}")` のインスタンス 1 つで全入力を処理する。
   - そのため、命名と衝突の状態はドキュメント全体で共有される。
3. **2 パスで生成する。**
   - 1 パス目で全入力を生成する。
   - remapping（§4.7）を作る。
   - 2 パス目で各フィールドを生成し直し、remap する。
   - 最後に `$defs` を remap してから `sort()` する。
4. **`sort()` で並べ替える**（`py:json_schema.py:GenerateJsonSchema.sort` / `_sort_recursive`）。
   - キーを再帰的にアルファベット順に並べる。
   - ただし `properties` と `default` の直下は並べ替えない。プロパティは宣言順のまま、default の値もそのままになる。
   - 癖 1: `examples` などに入った dict のキーも並べ替わる。FastAPI の出力で `[{"price":1,"name":"Foo"}]` が `[{"name":"Foo","price":1}]` になる [VERIFIED]。
   - 癖 2: `properties` / `default` という名前のプロパティでは、その中身が並べ替わらない。

**FastAPI 側の後処理**（P4 の範囲だが、比較時に必ず効く）[FA]:

- **description の切り詰め**: 各定義の `description` を `\f` の手前で切る。
- **トップレベルの title**: パラメータと body の最上位スキーマに `$ref` がなければ、`title` を `field_info.title or alias.title().replace("_", " ")` で付ける。
  - **`strip()` しない**ので、pydantic の規則と違う。`q_` → `"Q "`（末尾に空白）[VERIFIED]。
  - `Optional[Model]` の body には `{"anyOf":[{"$ref":...},{"type":"null"}],"title":"M"}` が付く [VERIFIED]。
- **最終出力**: `jsonable_encoder(OpenAPI(**output), by_alias=True, exclude_none=True)` で作る。
  - **キー順**: 各スキーマオブジェクトのキー順は、FastAPI の `fa:openapi/models.py:Schema` モデルのフィールド定義順になる。未知のキーは元の順で後ろに付く。pydantic のアルファベット順はここで上書きされる。定義順の前半は次のとおり。
    - `$schema, $vocabulary, $id, $anchor, $dynamicAnchor, $ref, $dynamicRef, $defs, $comment`
    - `allOf, anyOf, oneOf, not, if, then, else, dependentSchemas, prefixItems, items, contains, properties, patternProperties, additionalProperties, propertyNames, unevaluatedItems, unevaluatedProperties`
    - `type, enum, const, multipleOf, maximum, exclusiveMaximum, minimum, exclusiveMinimum, maxLength, minLength, pattern, maxItems, minItems, uniqueItems, maxContains, minContains, maxProperties, minProperties, required, dependentRequired`
    - `format, contentEncoding, contentMediaType, contentSchema`
    - `title, description, default, deprecated, readOnly, writeOnly, examples`
    - `discriminator, xml, externalDocs, example`
  - **数値キーワードは float に変わる**: FastAPI の `Schema` モデルが `float` 型で持つ `multipleOf`, `maximum`, `exclusiveMaximum`, `minimum`, `exclusiveMinimum` は float に変換される。
    - int フィールドの `ge=1` も **`"minimum": 1.0`** になる [VERIFIED]。
    - JSON は Python の float の repr になる（`1.0`、`0.1`、`1e+20`。指数が −4 未満または 16 以上なら指数表記）。
    - 長さ系（`maxLength` など）は int のまま。`default` / `examples` / `const` / `enum` は Any 型なので元の型のまま。
  - **None の除去**: 値が None のキーは再帰的に除かれる。したがって `"default": null` は出ない。
- **bytes の上書き**: FastAPI は `bytes_schema` を上書きし、`{"type":"string","contentMediaType":"application/octet-stream"}` を出す（設定があれば `contentEncoding: base64` も付く）。pydantic 本来の出力は `{"type":"string","format":"binary"}`。
- **推奨する分担**: `schema` パッケージは pydantic と同じ構造の JSON Schema（順序付き）を出す。上の FastAPI 固有の後処理は `openapi` パッケージで行う。FastAPI の調査ノートにない後処理（数値の float 化など）は報告の followups に挙げた。

### 4.1 型からスキーマへの対応

主な原典は `py:json_schema.py` の `*_schema` メソッド。[VERIFIED] は pydantic 単体の出力で確認した。

**スカラー型**:

| Python の型（core schema） | JSON Schema | Go の候補 |
|---|---|---|
| bool | `{"type":"boolean"}` | `bool` |
| int | `{"type":"integer"}` + 数値制約（±inf の値は落とす） | `int*` / `uint*` |
| float | `{"type":"number"}` + 数値制約 | `float32` / `float64` |
| str | `{"type":"string"}` + `minLength` / `maxLength` / `pattern` | `string` |
| bytes | pydantic: `{"type":"string","format":"binary"}`（base64 設定なら `base64url`）。FastAPI は §4.0 の上書き | `[]byte` |
| datetime | `{"type":"string","format":"date-time"}` | `time.Time` |
| date | `{"type":"string","format":"date"}` | （日付型を設ける場合） |
| time | `{"type":"string","format":"time"}` | |
| timedelta | `{"type":"string","format":"duration"}`（serialization で `ser_json_timedelta='float'` なら `{"type":"number"}`） | `time.Duration` |
| UUID | `{"type":"string","format":"uuid"}` | `schema.UUID` |
| Decimal | validation: `{"anyOf":[{"type":"number", 数値制約を float にしたもの}, {"type":"string"}]}`<br>serialization: `{"type":"string"}`<br>`max_digits` / `decimal_places` は出さない（`get_decimal_pattern` が既定で None を返す） | — |
| AnyUrl | `{"type":"string","format":"uri","minLength":1}`（HttpUrl は `"maxLength":2083` が付く） | `url.URL` |
| IPv4Address / IPv6Address / IPvAnyAddress | `format` が `ipv4` / `ipv6` / `ipvanyaddress` | `netip.Addr` |
| IPv4Network / IPvAnyNetwork | `format` が `ipv4network` / `ipvanynetwork`（interface 系は要確認） | `netip.Prefix` |
| Any | `{}` | `any` |
| None | `{"type":"null"}` | |

**コレクション型**:

| Python の型（core schema） | JSON Schema | Go の候補 |
|---|---|---|
| list[T] | `{"type":"array","items":T}` + `minItems` / `maxItems` | `[]T` |
| set[T] | 上に `"uniqueItems": true` が付く | |
| tuple[T, ...] | `{"type":"array","items":T}` | |
| tuple[A, B] | `{"type":"array","prefixItems":[A,B],"minItems":2,"maxItems":2}` | `[N]T`（要検討） |
| dict[K, V] | 下の規則 | `map[string]V` |

**dict[K, V] の規則**（`_common_dict_schema`）:

- 基本形は `{"type":"object","additionalProperties":V}`。V の `title` は外す。
- V が Any なら `"additionalProperties": true`。
- K に `pattern` があれば `"patternProperties": {pattern: V}`。
- K がそれ以外の制約付き文字列か `$ref` なら `propertyNames` も付ける。
- K が int なら単に `additionalProperties` になる。

**合成型**:

| Python の型（core schema） | JSON Schema | Go の候補 |
|---|---|---|
| Literal | §4.6 | `enum` タグ（D2） |
| Enum | `$defs` に入れる（§4.6）。フィールドは `$ref` | 名前付きの列挙型（D2） |
| BaseModel | `$defs` に入れる（§4.4）。フィールドは `$ref` | struct |
| Optional[T] | `anyOf:[T, {"type":"null"}]`（§4.5） | `*T` |
| Union | `anyOf`（§4.5） | |

### 4.2 制約からキーワードへの写像（`py:json_schema.py:GenerateJsonSchema.ValidationsMapping`、`update_with_validations`）

| 対象 | 制約 → キーワード |
|---|---|
| 数値（int / float） | `multiple_of` → `multipleOf`<br>`le` → `maximum`<br>`ge` → `minimum`<br>`lt` → `exclusiveMaximum`<br>`gt` → `exclusiveMinimum` |
| str | `min_length` → `minLength`<br>`max_length` → `maxLength`<br>`pattern` → `pattern` |
| bytes | `minLength` / `maxLength` |
| 配列（list / tuple / set） | `min_length` → `minItems`<br>`max_length` → `maxItems` |
| オブジェクト（dict） | `min_length` → `minProperties`<br>`max_length` → `maxProperties` |

- **値の型**: Python の値をそのまま入れる。pydantic 単体なら int は int のままで、FastAPI が後で float にする（§4.0）。
- **Decimal**: 数値制約は number 側の候補に float として入る。
- **出力しない制約**: date / datetime の比較制約、`allow_inf_nan`、`strip_whitespace` など。
- **Optional に付けた制約**: 内側の型に掛かる。
  - `Optional[Annotated[list[int], Field(min_length=1)]]` → `anyOf:[{"type":"array","items":{...},"minItems":1},{"type":"null"}]` [VERIFIED]。
  - FastAPI の `Query(max_length=5)` を `str | None` に付けた場合も同じ [VERIFIED]。
- **型に合わない制約**: `py:_internal/_known_annotated_metadata.py` の `constraint_schema_pairings` が型ごとに許す制約を決める。許されない組み合わせは、Python 側のバリデータと `pydantic_js_updates` で補う。Go では登録時エラーにするのが自然である。

### 4.3 フィールド

原典: `py:json_schema.py` の `_named_required_fields_schema` / `_get_alias_name` / `field_title_should_be_set` / `get_title_from_name` / `field_is_required` / `default_schema` / `encode_default` / `handle_ref_overrides`。

**properties のキー**:

- alias を使う。validation モードでは `validation_alias`、serialization モードでは `serialization_alias`。
- Go では両方とも json タグの名前になる。

**required**:

- default を持たないフィールド（core schema の型が `default` でないもの）を宣言順に並べる。空なら `required` キーを出さない。
- serialization モードでも同じである（`json_schema_serialization_defaults_required` の既定は False）。例外は `exclude_if` を持つフィールド。

**title**:

- **付ける条件**: フィールドのスキーマに `title` がなく、`field_title_should_be_set` が真なら付ける。
- **導出の規則**: `get_title_from_name(name)` = Python の `name.title().replace('_', ' ').strip()`。`name` は alias である。
- **Python の `str.title()` の意味論**:
  - 大文字小文字の区別がある文字（cased）の連続を 1 語とする。
  - 各語の先頭を titlecase にし、残りを小文字にする。
  - 数字、`_`、`-`、`'`、`.` などの後の文字は新しい語の先頭になる。
- **例** [VERIFIED]:

  | name | title |
  |---|---|
  | `item_id` | `Item Id` |
  | `itemID2fa` | `Itemid2Fa` |
  | `aliasName` | `Aliasname` |
  | `HTTPStatus` | `Httpstatus` |
  | `3d_model` | `3D Model` |
  | `a1b2c3` | `A1B2C3` |
  | `x__y` | `X  Y`（空白 2 つ） |
  | `_private` | `Private` |
  | `trailing_` | `Trailing` |
  | `x-token` | `X-Token` |
  | `user.name` | `User.Name` |
  | `o'neil` | `O'Neil` |
  | `snake_case_ID` | `Snake Case Id` |
  | `ß_straße` | `Ss Straße` |

  - 最後の例は Unicode の完全なケースマッピングによる。Go の `unicode.ToTitle` は単純マッピングしかしないので差が出る（compat_notes）。
- **title を付けない場合**: スキーマが ref を持つ場合（モデル、enum、再帰定義）と `definition-ref` の場合。判定は `default` / `nullable` / 関数ラッパーを再帰的にたどって行う。
  - したがって `Optional[Model]` と `Model` のフィールドには title がない。`list[Model]` には title が付く [VERIFIED]。
- **明示した title**: `Field(title=...)` は常に使う。

**その他のメタデータ**:

- `description`、`examples`（list）、`deprecated: true`、`json_schema_extra`（dict ならマージ、callable なら呼び出し）を付ける。
- 付け方は metadata の `pydantic_js_updates` / `pydantic_js_extra` / `pydantic_js_functions`（`py:json_schema.py:generate_inner`）。

**default**:

- `encode_default` は `TypeAdapter(type(default)).dump_python(default, mode='json', by_alias=True)` で JSON 値にする。型ごとの結果は次のとおり [VERIFIED]。

  | 型 | default の JSON |
  |---|---|
  | int / float | 元の型のまま（float フィールドでも `= 1` なら `1`） |
  | Enum | 値（`"red"`） |
  | set | **ソートした list**（`default_schema` で `sorted`） |
  | tuple | list |
  | datetime | `"2020-01-02T03:04:05Z"`（UTC は `Z`、マイクロ秒があれば 6 桁） |
  | date | `"2020-01-01"` |
  | time | `"01:02:00"` |
  | timedelta | ISO 8601 の期間（`"PT1M30S"`、`"P1D"`、`"P1Y35D"`（400 日）、`"-PT1S"`、`"PT0S"`） |
  | Decimal | 文字列（`"1.5"`） |
  | bytes | UTF-8 文字列 |
  | UUID | 文字列 |
  | モデル | dict（キーは alias） |
  | None | `null`（FastAPI が除去する） |

- 直列化できない値は default を省き、警告を出す。

**`$ref` と兄弟キー**:

- フィールドのスキーマは `{"$ref": ..., "default": ..., "description": ...}` のように、`$ref` と兄弟キーを並べる（`allOf` で包まない）[VERIFIED]。
- `handle_ref_overrides` は、参照先の定義と同じ値を持つ兄弟キーを削除する。

**serialization モードだけの規則**:

- computed field を含める。`readOnly: true` が付き、`exclude_if` がなければ required になる [VERIFIED]。
- `exclude=True` のフィールドを含めない（`field_is_present`）。

### 4.4 モデル（`py:json_schema.py:model_schema` / `_update_class_schema` / `model_fields_schema`）

- **基本形**: `{"type":"object","properties":{...},"required":[...]}`。
- **title**: 次の優先順で決める。
  1. `model_config["title"]`
  2. `model_title_generator`
  3. `cls.__name__`（パラメータ付きの generic は `"Page[Item]"`、`"Page[Union[int, NoneType]]"` などになる）[VERIFIED]
- **description**: docstring を `inspect.cleandoc` で整えたもの（FastAPI は `\f` で切る）。`BaseModel` 自身には付けない。
- **additionalProperties**: `extra='forbid'` なら `false`、`'allow'` なら `true`（extras のスキーマがあればそれ）、`'ignore'` なら出さない。
- **その他**: config の `json_schema_extra` をモデルの階層でマージする。`@deprecated` が付いていれば `deprecated: true`。
- **再帰モデル**: 自分自身への `$ref` になり、定義は 1 つだけ作る [VERIFIED]。

### 4.5 anyOf と null（`py:json_schema.py:nullable_schema` / `union_schema` / `get_union_of_schemas` / `get_flattened_anyof`）

- **nullable**: 内側が `{"type":"null"}` そのものならそれを返す。それ以外は `anyOf:[inner, {"type":"null"}]`（null は最後）。
- **union**:
  - 各候補を生成する。省略や生成不能の候補は飛ばす。
  - 1 個だけならそのスキーマを返す。
  - 2 個以上なら `get_flattened_anyof` を通す。キーが `anyOf` だけの候補はその中身を展開し、等しいスキーマを除き（先勝ち）、残りが 1 個ならそれを返す。
  - 例: `Union[int, Optional[str]]` → `anyOf:[integer, string, null]` [VERIFIED]。
- **union_format**: 既定の `'any_of'` を使う（FastAPI は変えない）。
- **判別 union**: `oneOf` + `discriminator` になる（`tagged_union_schema`。未実測。要確認）。

### 4.6 Enum と Literal（`py:json_schema.py:enum_schema` / `literal_schema`）

**Enum**:

- 形は `{"title": クラス名, "description": cleandoc(docstring), "enum": [値の JSON], "type": ...}`。
  - docstring が空か `"An enumeration."` なら description を省く。
- `type` は次の規則で決める。
  - str を継承しているか、値がすべて str → `string`。
  - int → `integer`、float → `number`。
  - 値がすべて bool → `boolean`、すべて list → `array`。
  - 型が混在していれば `type` を出さない。
- ref を持つので `$defs` に入る。フィールドは `{"$ref"}`（+ 値の default）になる。

**Literal**:

- 値が 1 個なら `const`、複数なら `enum`。
- 値の Python の型がすべて同じなら `type` を付ける（str / int / float / bool / list / None → `"null"`）。
- `Literal[1, True]` は型が `{int, bool}` に分かれるので `type` なし。

### 4.7 `$defs` の命名と衝突時の規則（P1-14 の素材）

原典:
- `py:json_schema.py` の `get_defs_ref` / `normalize_name` / `_DefinitionsRemapping.from_prioritized_choices` / `_build_definitions_remapping`
- `py:_internal/_type_refs.py`
- `py:_internal/_repr.py:display_as_type`

**1. core ref の書式**:

- モデル: `{module}.{qualname}:{id(origin)}{args}`。
  - args は、型引数ごとの `display_as_type(arg) + ":" + id(arg)` を `,` でつなぎ、`[...]` で囲む。
  - 型引数の表示に **モジュール名は付かない**（クラスは `__qualname__`）。
- enum: `{module}.{qualname}:{id}`。
- dataclass / TypedDict: モデルと同様。

**2. `display_as_type` の表示**:

| 型 | 表示 |
|---|---|
| クラス | `Item` |
| generic alias | `list[int]`、`dict[str, int]` |
| Union / Optional | `Union[int, NoneType]`（`, ` でつなぐ。`int \| None` も同じ） |
| Literal | `Literal['a', 'b']` |

**3. `get_defs_ref` が作る候補**（優先順）:

| 順 | 候補 | 例（`__main__.Page[Item]`、validation） |
|---|---|---|
| 1 | short ref を正規化したもの（各要素のモジュールパスを除く） | `Page_Item_` |
| 2 | 1 + `-Input` / `-Output` | `Page_Item_-Input` |
| 3 | ID を除いた完全な ref を正規化したもの | `__main____Page_Item_` |
| 4 | 3 + モード | `__main____Page_Item_-Input` |
| 5 | 3 + `__{occurrence}` | `__main____Page_Item___1` |
| 6 | 4 + `__{occurrence}`（内部で使う一意なキー） | |

- `normalize_name`: `[a-zA-Z0-9.\-_]` 以外の文字を `_` にし、そのあと `.` を `__` にする。
- `occurrence`: 同じ「完全な ref（ID なし）」で異なるクラスオブジェクト（ID 違い）に、出現順で 1, 2, … を振る。

**4. remapping の手順**:

- 各定義について、候補を先頭から調べる。
- 「その候補を共有するすべての定義のスキーマを JSON の等価性で重複除去したら 1 種類になる」最初の候補を採用する。
- 内側の定義が単純な名前になると外側の比較結果が変わるので、不動点まで繰り返す（最大 100 回）。

**5. 帰結** [VERIFIED]:

- **片方のモードでしか使わないモデル**: 単純な名前（`Item`）になる。
- **両方のモードで使い、スキーマが同じモデル**: 単純な名前になる（例: default 付きフィールドしか差がない `WithDefault`）。
- **両方のモードで使い、スキーマが異なるモデル**: `Item-Input` / `Item-Output` になる。ネストしたモデルが分かれると、参照先が変わるので外側のモデルも分かれる。
- **短い名前が衝突する別モデル**: 衝突した **すべて** がモジュール修飾名になる。
  - 例: `__main____Item`、`pkg__moda__Item`、`pkg__modb__Item`（`__main__` のものも修飾される）。
- **generics**:

  | Python の型 | 定義名 |
  |---|---|
  | `Page[int]` | `Page_int_` |
  | `Page[Item]` | `Page_Item_` |
  | `Page[list[Item]]` | `Page_list_Item__` |
  | `Page[Optional[int]]` | `Page_Union_int__NoneType__` |
  | `Pair[str, Item]` | `Pair_str_Item_` |
  | `Pair[int, Union[str, int]]` | `Pair_int_Union_str__int__` |
  | `Page[Page[int]]` | `Page_Page_int__` |

  - title は `"Page[Item]"` などになる。

**6. validation と serialization でスキーマが変わる主な原因**（= `-Input` / `-Output` に分かれる条件）:

- Decimal（anyOf と string の差）
- computed field（readOnly のプロパティが増える）
- `exclude=True`
- `serialization_alias` と validation の alias が異なる場合
- `PlainSerializer` などの `return_schema`
- before / wrap バリデータの `json_schema_input_type`
- `Json[T]`
- `ser_json_timedelta='float'`
- `json_schema_serialization_defaults_required=True`

**7. PLAN の Q-07 への答え**: Go でも、全モデルについて両モードのスキーマを生成し、上の remapping で名前を決めればよい。差の判定を個別の規則で作る必要はない。

**8. FastAPI での最終形**: `components.schemas` はキーでソートされ [FA]、参照は `#/components/schemas/{name}` になる。

### 4.8 Go への写像メモ（P1-07 / P1-14 への申し送り）

- **命名アルゴリズム**: §4.7 をそのまま移植するのが最も確実である。
  - core ref に当たるキーは「パッケージパス + 型名 + 型引数 + 型の同一性」で作る。
  - Go の `reflect.Type.String()` / `Name()` は、generic の型引数に **完全なパッケージパス** を含む（例: `Page[github.com/x/m.Item]`）。`display_as_type` 相当の、パッケージ名を除いた表示を P1-14 で定める必要がある。
- **関数内のローカル型**: `PkgPath` と `Name` が同じになるので、occurrence の番号で区別する（§4.7）。
- **名前付きの非 struct 型**（`type Tags []string`）: Python の型エイリアスと同様にインライン展開するのが自然である。列挙型だけは `$defs` に入れる（D2）。P1-14 で決める。
- **ポインタ**: `*T` は `Optional[T] = None` に当たる。anyOf + null、required に含めない、`default` を出さない（FastAPI が除去する）。`*Model` のフィールドには title が付かない。
- **float フィールドの default**: Python は `= 1` と `= 1.0` で出力が変わる（`1` / `1.0`）。Go の `default:"1"` タグをどう表すかは P1-07 で決める（要確認）。
- **数値の書式**: FastAPI の後処理（float 化と Python の repr）は `openapi` 側で再現する（§4.0）。

---

## 5. 要確認・未確定の事項

- **jiter の整数文法**: `NumberInt::try_from` の正確な文法（§3.2 の 1）。挙動は実測で補ったが、原典は未読。
- **uuid の group 4**: braced / urn の入力で、グループ 4 の長さの算出が範囲の外を含む点（§3.11）。
- **datetime のタイムスタンプの下限**: speedate の doc コメント（1600 年）と実装（0000 年）の食い違い（§3.6）。
- **union のラベル**: 制約付きの型（`constrained-str` など）でのラベル名（§3.16）。
- **判別 union**: 検証と JSON Schema の挙動は未実測。
- **EmailStr**: reason の文言（email-validator ライブラリ）。
- **timedelta の比較制約**: ctx の文字列表現。`gt=timedelta(seconds=1)` で `"1 second"` になり、input も `0.0` で出た。出所は未確認。
- **Python 版による差**: Python の `json.loads` の文言は Python の版で異なる（付録 A は 3.13 での値）。FastAPI の golden をどの Python で作るかに依存する。
- **Unicode の titlecase**（`ß` → `Ss`）と、Rust regex と Go RE2 の Unicode クラスの差。報告の compat_notes と decisions_needed に挙げた。

---

## 付録 A. Python の `json.loads` のエラー（FastAPI の `json_invalid`。Python 3.13 で確認）

- FastAPI は body の `JSONDecodeError` を次の形に変換する（`fastapi-core.md` §6）。
  ```
  {"type":"json_invalid","loc":["body", e.pos],"msg":"JSON decode error","input":{},"ctx":{"error": e.msg}}
  ```
- **`pos` は文字単位の位置**であり、バイト位置ではない。
- 文言は pydantic ではなく CPython の `json` モジュールが出す [VERIFIED]。

| 入力 | `e.msg` | `e.pos` |
|---|---|---|
| （空文字列） | Expecting value | 0 |
| `{` | Expecting property name enclosed in double quotes | 1 |
| `{"a":` | Expecting value | 5 |
| `{"a" 1}` | Expecting ':' delimiter | 5 |
| `{"a":1 "b":2}` | Expecting ',' delimiter | 7 |
| `[1,]` | Illegal trailing comma before end of array | 2 |
| `{"a":1,}` | Illegal trailing comma before end of object | 6 |
| `"abc` | Unterminated string starting at | 0 |
| `"a\x01"` | Invalid control character at | 2 |
| `"\q"` | Invalid \escape | 1 |
| `"\u12"` | Invalid \uXXXX escape | 2 |
| `1 2` | Extra data | 2 |
| `tru` | Expecting value | 0 |
| `{1:2}` | Expecting property name enclosed in double quotes | 1 |

- `NaN` / `Infinity` / `-Infinity` は**エラーにならない**（§0.2。報告の decisions_needed D3）。
