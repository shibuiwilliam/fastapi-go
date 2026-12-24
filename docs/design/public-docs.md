# 公開ドキュメントの設計（P14-01）

- 状態: 設計（P14-01、2026-12-23）。決定ログへの追記案は §9（D-076〜D-082）。ユーザー確認が要る事項は §10.1。
- 対象: 公開用のドキュメントサイト（`site/`）の構成・多言語・ビルドと公開・コードと出力の取り込み・機械検査（`tools/docscheck`）・執筆規約・ページ設計書（付録 A）。
- 前提（確定済み。本書では変えない）: D-071（構成は FastAPI に倣う、コードは `examples/` を取り込む、出力は golden から、事実は `api.md`・`compat.md`・godoc・`examples/` に限る、内部文書は複製せず要約とリンク、互換マトリクス 99 行すべてに対応ページ、`tools/docscheck` は stdlib のみ）、D-072（英語が主 `site/docs/en/`、日本語を追加 `site/docs/ja/`、mkdocs-material、GitHub Pages）、D-075（カスタムドメインなし、SECURITY の連絡先なし）、`CLAUDE.md` §12（公開サイトは英語主、内部 `docs/` は日本語）。
- いつ読むか: P14 の全タスク（P14-02 の実装、P14-03 の規約、各ページの執筆とレビュー、P14-19 のコントリビューター向け設計、P14-29 の日本語版）。ページを足す・動かすときは付録 A を先に直す（§1.2 の P-6）。
- 根拠に使った一次資料（2026-12-23 に確認）:
  - FastAPI: `.ref/fastapi/docs/en/mkdocs.yml`（nav・拡張）、`.ref/fastapi/docs/en/docs/**`（ページの構成と文体、`{* ../../docs_src/... hl[...] *}`、見出しの `{ #id }`）、`.ref/fastapi/scripts/docs.py`（言語ごとのビルド、未翻訳ページへの `missing-translation.md` の挿入、`non_translated_sections`）、`scripts/doc_parsing_utils.py`（翻訳の構造検査）、`scripts/translate.py`（`list_outdated`）、`scripts/playwright/`（スクリーンショットの生成）、`.github/workflows/build-docs.yml`。
  - mkdocs-material: 公式文書（Changing the language の `theme.language`・`extra.alternate`・Stay on page、Built-in search plugin の `lang`）、changelog（9.7.0 で maintenance mode、9.8.0 で Python 3.11 以上が必須、**2027-05-05 に EOL**）、PyPI（9.8.2 = 2026-11-19、9.8.3 = 2026-12-17）、`material/templates/base.html`（`extra.alternate` から `<link rel="alternate" hreflang>` を出す）。
  - MkDocs: 1.6.1（2024-08-30。2.0 は dev 版のみ）、`INHERIT`（設定の継承。dict は deep merge、list は置換、パスは書き換えない）、`validation`（1.5〜1.6）。
  - mkdocs-static-i18n: 1.3.1（2026-02-20）、`docs_structure`（`suffix` / `folder`）、`fallback_to_default`、`languages[].nav_translations`。
  - Zensical: `mkdocs.yml` をそのまま読むが「任意の MkDocs プラグインは実行しない」（compatibility/mkdocs/plugins）。
  - uv: `[tool.uv] exclude-newer`（RFC 3339 の時刻、または期間）。
  - GitHub Pages: `actions/configure-pages`・`upload-pages-artifact`・`deploy-pages`、権限 `pages: write`・`id-token: write`、環境 `github-pages`。

---

## 1. 読者・ページの方針・サイト全体の nav

### 1.1 読者と章

| 読者 | 章（`site/docs/en/` の下） | 手本（FastAPI） |
|---|---|---|
| 利用者（FastAPI Go で Web API を作る Go エンジニア。FastAPI を知る人と知らない人の両方） | `index`・`features`・`install`・`quickstart`・`learn/`・`tutorial/`・`advanced/`・`graphql/`・`grpc/`・`cli/`・`editor-support`・`deployment/`・`how-to/`・`reference/`・`migration/`・`compatibility/`・`about/`・`release-notes` | `index.md`、`features.md`、`learn/`、`python-types.md`、`async.md`、`tutorial/`、`advanced/`、`fastapi-cli.md`、`editor-support.md`、`deployment/`、`how-to/`、`reference/`、`about/`、`release-notes.md` |
| コントリビューター | `contributing/`（詳細は P14-19 が本書 §7 と付録 A.10 を詳細化する） | `contributing.md`、`help-fastapi.md`、`translations.md`、`management.md`、`ai-development.md` |

章の並びは FastAPI の nav の順を保ち、Go 固有の章（GraphQL・gRPC・CLI）は FastAPI が `fastapi-cli.md` を置く位置（高度なガイドの後、デプロイの前）に入れる。FastAPI を知る読者のための移行・互換性の章（`migration/`・`compatibility/`）はリファレンスの後に独立したタブとして置く。

### 1.2 ページの方針

- **P-1（パスの一致）**: 互換マトリクス（`docs/compat.md` §3）の 99 ページは、**FastAPI と同じ相対パス**に置く（例: `tutorial/body.md` → `site/docs/en/tutorial/body.md`。公開 URL は `…/tutorial/body/`）。FastAPI の URL のドメインを差し替えれば対応ページに着く。Python 固有の話題のページ（`advanced/advanced-python-types.md`、`advanced/dataclasses.md`、`advanced/wsgi.md`、`how-to/migrate-from-pydantic-v1-to-pydantic-v2.md`）も同じパスに置き、Go での代替か「対応しない」理由を書く（表題は Go に合わせて変えてよい）。これで「マトリクスの各行に対応ページがある」をパスの存在だけで機械的に検査できる（§5 の C06）。
  - 理由: FastAPI から来る読者が URL で対応ページを引ける。リダイレクト用のプラグイン（Zensical 非互換になりうる。§3.8）が要らない。
  - トレードオフ: `advanced-python-types` のように URL に Python の語が残る。表題と本文で Go の話であることを明示して許容する。
- **P-2（表題）**: マトリクスのページの H1 は FastAPI の H1 と同じ英語にする（例: `Request Body`）。Python 固有の話題だけ Go に合わせる（例: `Plain Structs Instead of Dataclasses`）。
- **P-3（1 ページ 1 目的）**: FastAPI の 1 ページが扱う範囲を超えない。Go 固有の補足が長くなるときは Go 固有の章にページを足し、リンクで結ぶ。
- **P-4（Go 固有の章）**: FastAPI に無い機能（GraphQL・gRPC・CLI と vet・デプロイの Go 固有の話題・移行・互換性）は独立した章に置く。FastAPI の章（tutorial・advanced・how-to）には Go 固有のページを足さない（マトリクスとの 1 対 1 を保つ）。
- **P-5（FastAPI との違い）**: マトリクスのページと、付録 A の `Differences` 列に要点があるマトリクス外のページ（`learn/go-types.md` など、FastAPI のページを置き換えたもの）には「Differences from FastAPI」節を置く（§6.7、C06）。
- **P-6（設計が先）**: ページの追加・移動・削除は、本書の付録 A に行を足して（または直して）から行う。`docscheck` が nav と付録 A の一致を検査する（C05）。執筆担当（docs）はページを勝手に増やさない。

### 1.3 nav

mkdocs-material の `navigation.tabs` と `navigation.indexes` を使い、トップレベルをタブにする。FastAPI はセクション名に空文字列 `""` を使うが、mkdocs-material での表示を保証できないので、**セクションには英語の表題を付け、ページは表題なしのパスだけを書く**（ページの表題は H1 から取られる。日本語版では翻訳された H1 が出る）。セクションの日本語表題は `site/i18n/ja/nav.tsv` で与える（§2.2）。

nav は `site/mkdocs.yml` に書き、`docscheck` が読める次の部分集合に限る（§5 の C04）: `- path.md`、`- Section Title:` と 2 スペース字下げの入れ子のリスト。`- Title: path.md`（表題の明示）と外部 URL は使わない。

```yaml
nav:
  - FastAPI Go: index.md          # 唯一の例外: トップページの表題（FastAPI と同じ書き方）
  - features.md
  - Learn:
    - learn/index.md
    - install.md
    - quickstart.md
    - Go for FastAPI developers:
      - learn/go-types.md
      - learn/concurrency.md
      - learn/python-to-go.md
    - Tutorial - User Guide:
      - tutorial/index.md
      - tutorial/first-steps.md
      # … FastAPI の nav と同じ順で 51 ページ（付録 A.2 の順）
      - Dependencies:
        - tutorial/dependencies/index.md
        # …
      - Security:
        - tutorial/security/index.md
        # …
    - Advanced User Guide:
      - advanced/index.md
      # … FastAPI の nav と同じ順で 36 ページ（付録 A.3 の順）
    - GraphQL:
      - graphql/index.md
      # …（付録 A.4）
    - gRPC:
      - grpc/index.md
      # …
    - CLI and Tools:
      - cli/index.md
      # …
      - editor-support.md
    - Deployment:
      - deployment/index.md
      # …（付録 A.5）
    - How To - Recipes:
      - how-to/index.md
      # … FastAPI の nav と同じ順で 12 ページ（付録 A.6 の順）
  - Reference:
    - reference/index.md
    # …（付録 A.7）
  - Coming from FastAPI:
    - migration/index.md
    # …
    - Compatibility:
      - compatibility/index.md
      - compatibility/matrix.md
      - compatibility/differences.md
  - Contributing:
    - contributing/index.md
    # …（付録 A.10）
  - About:
    - about/index.md
    # …（付録 A.9）
  - release-notes.md
```

nav の実体（全エントリ）は P14-02 が付録 A の表の順（付録 A の各節の表は nav の順に並べてある）で書き起こす。`- FastAPI Go: index.md` だけは表題の明示を許す（C04 の例外）。

### 1.4 互換マトリクスの外にある FastAPI のページの扱い

マトリクスの 99 ページは P-1 のとおり同じパスに置く。それ以外の FastAPI のページは次のとおり扱う（「対応しない」はページを作らない。理由は本表を正とし、必要なら `about/faq.md` で触れる）。

| FastAPI のページ | 扱い | FastAPI Go のページ | 理由 |
|---|---|---|---|
| `index.md`・`features.md`・`learn/index.md` | 対応 | 同じパス | |
| `python-types.md` | 置換 | `learn/go-types.md` | Python の型ヒントの入門を、Go の型・struct タグ・ポインタと `Opt[T]`・ジェネリクスの入門に置き換える |
| `async.md` | 置換 | `learn/concurrency.md` | `async`/`await` の代わりに goroutine・`context.Context`・既定は逐次で並列はオプトイン（`architecture.md` §7）を説明する |
| `virtual-environments.md` | 置換 | `install.md` | venv の代わりに Go のモジュールとツールチェーン（`go.mod` の `go 1.25`） |
| `environment-variables.md` | 対応しない | （`advanced/settings.md`・`deployment/concepts.md` で扱う） | Python 固有の説明（`os.getenv`、PATH と venv）が中心で、Go の利用者に独立したページは要らない |
| `fastapi-cli.md` | 置換 | `cli/index.md`・`cli/dev-and-run.md` | `fastapi dev/run` → `fastapi-go dev/run`（P12-02） |
| `editor-support.md` | 置換 | `editor-support.md` | VS Code 拡張の代わりに gopls・`fastapi-go vet` |
| `ai-development.md` | 目的が異なる | `contributing/ai-development.md` | FastAPI は「AI エージェントに FastAPI アプリを書かせる」話。本プロジェクトは「AI 支援で本プロジェクトを開発している」ことと外部コントリビューターへの期待を書く（P14-24） |
| `deployment/*`（8 ページ） | 対応 | `deployment/` の同名ページ | |
| `deployment/fastapicloud.md` | 対応しない | — | 特定の商用サービスの案内で、本プロジェクトに該当しない |
| `reference/*` | 置換 | `reference/*`（粒度は異なる） | API リファレンスの正は pkg.go.dev（godoc）。サイトは概要・表・導線を置く（P14-17） |
| `resources/index.md`・`fastapi-people.md`・`external-links.md`・`newsletter.md` | 対応しない | — | コミュニティの規模に依存する案内で、v0.1.0 時点では内容がない |
| `help-fastapi.md` | 置換 | `about/help.md` | |
| `contributing.md`・`translations.md`・`management.md` | 置換 | `contributing/index.md`・`contributing/translations.md`（`management.md` の内容は `contributing/index.md` の一節） | |
| `project-generation.md` | 置換 | `cli/new.md` | テンプレートの案内を `fastapi-go new` の雛形生成に置き換える |
| `about/index.md`・`alternatives.md`・`history-design-future.md`・`benchmarks.md` | 対応 | `about/` の下（`about/alternatives.md` など） | マトリクス外なのでパスは自由。About の章にまとめる |
| `release-notes.md` | 対応 | `release-notes.md` | 正は `CHANGELOG.md`（P14-25）。§4.5 の取り込みで写す |
| `_llm-test.md`・`agent-banner.md`・`translation-banner.md` | 対応しない | — | FastAPI の内部用 |

---

## 2. 多言語

### 2.1 方式の選定

2 案を比べ、**案 B（言語ごとのビルド）を採る**。

| 観点 | 案 A: mkdocs-static-i18n（`docs_structure: folder`、1 回のビルド） | 案 B: 言語ごとのビルド（FastAPI の方式。staging は Go の `tools/docsmacro`） |
|---|---|---|
| 手本との一致 | FastAPI は使っていない | FastAPI の `scripts/docs.py`（`stage_zensical_docs`）と同じ: 英語を写し、翻訳があるページだけ上書きし、無いページに未翻訳の告知を挿入して、言語ごとに設定を書いてビルドする |
| mkdocs-material の推奨 | — | 公式文書が「言語ごとに別のプロジェクトをサブフォルダに置き、言語セレクタでつなぐ」ことを推奨している（HTML の 1 文書 1 言語のため） |
| 未翻訳ページの表示 | `fallback_to_default: true`（既定）で英語の内容を出すが、テンプレートから「フォールバックのページ」を判別する方法が文書化されておらず、バナーを出せない | staging が告知のバナーと `i18n_fallback: true` のメタデータを挿入する（§2.3） |
| Zensical（mkdocs-material の後継）との互換 | Zensical は任意の MkDocs プラグインを実行しない。移行時に作り直しになる | FastAPI が Zensical で同じ方式を使っている。生成器を差し替えるだけで済む（§3.8） |
| 依存 | Python のパッケージが 1 つ増える（1.3.1、2026-02） | 増えない。staging はコードの取り込み（§4）と同じ Go のツールで行う |
| ビルド時間 | 1 回 | 言語数の回数（2 言語で十数秒。問題にならない） |
| nav の翻訳 | `nav_translations` | staging が `site/i18n/ja/nav.tsv` でセクション名を置き換えた nav を書く |
| 言語の切り替え | `reconfigure_material` が `extra.alternate` を作る | staging が `extra.alternate` を書く。mkdocs-material 9.7 以降の Stay on page が同じパスのページへ移る（未翻訳ページもフォールバックで同じパスにあるので常に移れる） |

- 案 B のトレードオフ: `mkdocs serve` は staging 済みのディレクトリを見るので、ソースの変更を staging し直す常駐プロセスが要る（`docsmacro stage -watch`。§3.4）。設定は「基本設定 + 言語ごとの差分」の 2 層になる（MkDocs の `INHERIT`）。
- 配置は D-072 のとおり `site/docs/en/` と `site/docs/ja/`（フォルダ構造）。案 B ではこれがそのまま staging の入力になる。suffix 構造（`body.ja.md`）は採らない。

### 2.2 ディレクトリと staging

```
site/docs/en/**            英語（正）。全ページと画像・CSS
site/docs/ja/**            日本語訳だけ（英語と同じ相対パス）。画像は置かない（英語のものを使う）
site/i18n/languages.tsv    code<TAB>name<TAB>enabled<TAB>search_lang   例: ja<TAB>日本語<TAB>false<TAB>ja,en
site/i18n/ja/nav.tsv       英語のセクション名<TAB>日本語のセクション名
site/i18n/ja/strings.tsv   key<TAB>value（site_description、§4.5 の生成文言など）
site/i18n/ja/missing-translation.md    未翻訳ページの告知
site/i18n/ja/outdated-translation.md   古い翻訳の告知
site/i18n/ja/translation-note.md       翻訳ページの注記（英語版が正であること、英語版へのリンク）
```

`docsmacro stage` が言語 L ごとに `site/build/stage/L/` を作る（§3.1、§4.6）。

1. `site/docs/en/` を `site/build/stage/L/docs/` に写す（画像・CSS を含む。日本語版も同じ画像を使う）。
2. L が `en` 以外なら、各ページ P について:
   - `site/docs/L/P` があれば、それで置き換え、H1 の直後に `translation-note.md` を挿入する。front matter の `source_hash` が英語版の現在のハッシュ（§2.6）と違えば `outdated-translation.md` も挿入する。
   - なければ英語のまま、H1 の直後に `missing-translation.md` を挿入し、front matter に `i18n_fallback: true` を足す。
   - ただし翻訳しない節（`reference/`、`release-notes.md`、`compatibility/matrix.md`）は告知を挿入しない（FastAPI の `non_translated_sections` と同じ考え方。生成される表は §4.5 の文言で各言語になる）。
3. 取り込みのディレクティブを展開する（§4）。スニペットは言語ごとに解決する（`site/snippets/L/` → なければ `site/snippets/en/`）。
4. `stub: true` のページに執筆中の告知を挿入する（§5 の C16）。
5. 言語ごとの設定 `site/build/stage/L/mkdocs.yml` を書く（§3.3）。L が `en` 以外なら nav のセクション名を `nav.tsv` で置き換えた nav 全体を書く（MkDocs の `INHERIT` は list を置き換えるので、nav は全体を書く必要がある）。

出力: 英語はサイトのルート（`https://<owner>.github.io/fastapi-go/`）、日本語は `…/fastapi-go/ja/`。

### 2.3 未翻訳ページと古い翻訳

- 未翻訳: 英語の内容を日本語のサイトの同じパスで出し、告知「このページはまだ日本語に翻訳されていません。英語版を表示しています。」（`missing-translation.md`）を出す（FastAPI と同じ扱い）。検索エンジンの重複を避けるため、テンプレートの上書き（`site/overrides/main.html` の `extrahead` ブロック）で `page.meta.i18n_fallback` のページに `<meta name="robots" content="noindex, follow">` を出す。
- 古い翻訳: `source_hash` が英語版と違うページは翻訳を出したまま告知「英語版が更新されています。内容が古い可能性があります。」と英語版へのリンクを出す。`docscheck` は警告にする（C15）。
- 翻訳の注記: 翻訳済みページには、英語版が正であることと英語版へのリンクを `/// details` で出す（FastAPI の `translation-banner.md` と同じ考え方。P14-29 の翻訳は AI と人のレビューで作るので、その旨も書く）。

### 2.4 言語切り替え・hreflang・アンカー

- 言語セレクタ: staging が言語ごとの設定に `extra.alternate`（`name`・`link`・`lang`。mkdocs-material 7.0 以降）を書く。`link` はサイトの絶対 URL（`site_url` を基準）。言語が英語だけの間（P14-29 まで）は書かない（セレクタを出さない）。
- ページの移動: mkdocs-material 9.7 以降の Stay on page（実験的機能、設定不要）で、切り替え後も同じパスのページに留まる。
- hreflang: mkdocs-material の `base.html` は `extra.alternate` から `<link rel="alternate" hreflang>` を出すが、指す先は各言語の**ルート**である。P14-29 で、`site_meta` ブロックを上書きしてページ単位の alternate（翻訳済みのページだけ。フォールバックのページは出さない）に替える。v0.1.0（英語だけ）では対応不要。
- **アンカーの固定**: 日本語の見出しから自動生成されるアンカーは英語版と一致しない（`toc` の slugify は非 ASCII を落とす）。FastAPI と同じく、**英語版の h2〜h4 の見出しにはすべて明示の id を付ける**（`## Run it { #run-it }`。`attr_list`）。日本語版は英語版と同じ id を使う（C08・C15）。これでページ間リンク `../tutorial/body.md#run-it` が両言語で通る。

### 2.5 検索

- mkdocs-material の組み込みの search プラグインだけを使う（言語ごとのビルドなので索引も言語ごと）。
- 英語: `lang: en`（既定）。
- 日本語: `lang: [ja, en]`。日本語の分かち書きはクライアント側で行われる（公式文書: 日本語と韓国語は現在クライアント側で分割）。コードの識別子とフォールバックの英語ページのために `en` を併記する（JavaScript が 1 言語あたり約 15〜30 KB 増える）。`separator` は既定（サイトの言語から計算される）。
- Zensical は `lang` を無視し、テーマの言語を使う（移行時の差。§3.8）。

### 2.6 翻訳の同期検査

FastAPI の `scripts/doc_parsing_utils.py` の `check_translation`（取り込み、見出しの permalink、リンク、コードブロックを英語版と突き合わせる）と `scripts/translate.py` の `list_outdated`（git の最終コミット時刻の比較）に倣い、`docscheck` の C15 で次を検査する。

| 項目 | 内容 | 重大度 |
|---|---|---|
| 孤立 | `site/docs/ja/P` に英語版 `site/docs/en/P` が無い | error |
| 翻訳しない節 | `site/docs/ja/` の下に `reference/`・`release-notes.md`・`compatibility/matrix.md` がある（FastAPI の `ensure_non_translated` と同じ） | error |
| 構造 | 取り込みのディレクティブの並び、見出しの id の並び、リンク先の多重集合、コードブロックの数と言語が英語版と同じ（コードブロック内のコメントの翻訳は許す） | error |
| 古さ | front matter の `source_hash` が、英語版の正規化したソース（front matter を除き、改行を LF に、行末の空白を除いたもの）の SHA-256 の先頭 12 桁と一致しない | warning |
| 欠落 | 日本語版が無いページ | info（件数と一覧をまとめて出す） |
| nav | `nav.tsv` にないセクション名がある | error（日本語が有効なとき） |

- 古さの判定にハッシュを使う理由: git の時刻の比較は CI の浅い clone（`fetch-depth: 1`）で使えず、英語版の軽微な修正と区別できない点は同じである。ハッシュは手元でも CI でも決定的に動く。翻訳者は英語版に合わせ直したら `go run ./tools/docsmacro stamp site/docs/ja/<P>` で `source_hash` を書き直す。
- 翻訳の訳語は用語集（`about/glossary.md` の「Japanese」列。§6.5）に従う。機械検査はしない（レビューで見る）。

### 2.7 日本語版の有効化（P14-29）

1. `site/i18n/languages.tsv` の `ja` を `enabled=true` にする。
2. `nav.tsv`・`strings.tsv`・告知の 3 ファイルを書く（P14-02 が雛形を置く）。
3. `site/overrides/main.html` にページ単位の hreflang と `noindex` を足す（§2.3・§2.4）。
4. 訳したページから順に置く。未訳はフォールバックで出る。`contributing/translations.md` に手順を書く（FastAPI の `translations.md` が手本）。

---

## 3. ビルドと公開

### 3.1 ディレクトリ構成

```
site/
├── mkdocs.yml            基本設定（英語）。nav、テーマ、拡張、検証。直接ビルドせず、docsmacro stage の INHERIT 経由で使う
├── pyproject.toml        開発専用の Python 環境（uv）。Go の依存ではない
├── uv.lock
├── .python-version       3.12（compat/python と同じ）
├── docs/
│   ├── en/               英語のページ、img/、css/
│   └── ja/               日本語訳（§2.2）
├── i18n/                 言語の一覧、nav と文言の翻訳、告知（§2.2）
├── snippets/en/          ページ間で共有する Markdown の断片（§4.5）。snippets/ja/ はその翻訳
├── overrides/            テーマの上書き（main.html。最小限）
├── docscheck/            docscheck の設定（許可リスト、禁止表現。§5.3）
├── screenshots/          スクリーンショットの生成スクリプト（Playwright。§6.8）
└── build/                gitignore。stage/<lang>/（展開済みの Markdown と言語ごとの mkdocs.yml）、html/（公開物）
tools/docsmacro/          staging・取り込みの展開・補助コマンド（Go、stdlib のみ。§4.6）
tools/docscheck/          機械検査（Go、stdlib のみ。§5）
tools/internal/docsfmt/   両ツールが共有する解析（Markdown の走査、ディレクティブ、nav、付録 A の表、compat.md §3）
```

- `site/` には Go のファイルを置かない（`go build ./...` の対象外）。
- `tools/docsmacro`・`tools/docscheck`・`tools/internal/docsfmt` は depguard の `core` 規則（標準ライブラリと本モジュールだけ）がそのまま効く。
- `.gitignore` に `site/build/` を足す（P14-02）。

### 3.2 Python 環境とバージョンの固定

`site/pyproject.toml`（`compat/python/pyproject.toml` と同じ書き方。`package = false`）:

```toml
[project]
name = "fastapi-go-docs"
version = "0.0.0"
description = "Documentation site builder for FastAPI Go (development only)"
requires-python = ">=3.11"          # mkdocs-material 9.8.0 から 3.11 以上が必須
dependencies = [
    "mkdocs==1.6.1",                # 2.0 は dev 版のみで、mkdocs-material は <2 に制限している
    "mkdocs-material==9.8.2",
]

[dependency-groups]
screenshots = ["playwright==<P14-02 が下の規則で選ぶ>"]

[tool.uv]
package = false
exclude-newer = "2026-12-09T00:00:00Z"   # lock を作る日の 14 日前（下の規則）
```

- **版の規則**: 直接の依存は `==` で固定する。版は「lock を作る日の 14 日以上前にアップロードされた最新の安定版」とし、`[tool.uv] exclude-newer` に「lock を作る日 − 14 日」の UTC の時刻を書いて、推移的な依存（pymdown-extensions、Pygments、Markdown など）にも同じ規則を効かせる。`uv.lock` をコミットし、ビルドは `uv sync --locked` / `uv run --locked` で行う。
  - 2026-12-23 時点の選定: mkdocs-material **9.8.2**（2026-11-19。9.8.3 は 2026-12-17 で 14 日未満。9.8.3 の修正は privacy プラグインの脆弱性で、本サイトは privacy プラグインを使わない）、mkdocs **1.6.1**。P14-02 の作業日がずれたら同じ規則で選び直す。
  - 相対期間（`exclude-newer = "14 days"`）は使わない。lock の再現性の扱いが uv の版に依存し、手元の uv（0.8 系）が対応していない可能性があるため。
- 更新の手順（`make docs-lock`）: `exclude-newer` を書き換え、直接の依存の `==` を規則で選び直し、`uv lock` を実行して、`make docs` が通ることを確かめる。四半期に 1 回か、セキュリティ修正が出たときに行う。
- `uv` の版: CI では `pip install uv==<版>`（既存の `compat` ジョブと同じやり方）で、同じ 14 日の規則で固定する。

### 3.3 `mkdocs.yml` の基本設定

`site/mkdocs.yml` は**パスを持つ設定を書かない**（`INHERIT` はパスを書き換えないため。`docs_dir`・`site_dir`・`theme.custom_dir` は言語ごとの設定に書く）。設定キーは mkdocs-material と MkDocs の公式文書で確認したものに限る。

```yaml
site_name: FastAPI Go
site_description: <P14-04 が書く。英語の 1 文>
site_url: https://<owner>.github.io/fastapi-go/      # go.mod の module パスと一致させる（C17）
repo_url: https://github.com/<owner>/fastapi-go
repo_name: <owner>/fastapi-go
edit_uri: edit/main/site/docs/en/
copyright: <§3.7>
theme:
  name: material
  language: en
  logo: img/logo.svg            # P14-04 で用意する。ファビコンも同じ
  favicon: img/favicon.png
  palette: <FastAPI と同じ 3 状態のトグル（system / light / dark）。色は P14-02 が決める>
  features:                      # FastAPI の mkdocs.yml の features から選んだ
    - content.code.annotate
    - content.code.copy
    - content.tabs.link
    - content.tooltips
    - navigation.footer
    - navigation.indexes
    - navigation.instant
    - navigation.path
    - navigation.tabs
    - navigation.tabs.sticky
    - navigation.top
    - navigation.tracking
    - search.highlight
    - search.share
    - search.suggest
    - toc.follow
  icon:
    repo: octicons/mark-github-24
plugins:
  - search                       # 組み込みの search だけ（§3.8）
markdown_extensions:             # FastAPI の構成から、取り込み系（mdx_include、markdown_include_variants、macros）を除いたもの
  abbr: null
  attr_list: null
  footnotes: null
  md_in_html: null
  tables: null
  toc:
    permalink: true
  pymdownx.betterem: null
  pymdownx.caret: null
  pymdownx.highlight:
    line_spans: __span
  pymdownx.inlinehilite: null
  pymdownx.keys: null
  pymdownx.mark: null
  pymdownx.tilde: null
  pymdownx.superfences:
    custom_fences:
      - name: mermaid
        class: mermaid
        format: !!python/name:pymdownx.superfences.fence_code_format ''
  pymdownx.blocks.admonition:
    types: [note, tip, info, warning, danger, fastapi]   # fastapi は独自の型（§6.3）
  pymdownx.blocks.details: null
  pymdownx.blocks.tab:
    alternate_style: true
validation:                      # MkDocs 1.6。CI は --strict で警告を失敗にする
  nav:
    omitted_files: warn
    not_found: warn
    absolute_links: warn
  links:
    not_found: warn
    anchors: warn
    absolute_links: warn
    unrecognized_links: warn
extra_css:
  - css/custom.css               # fastapi 型の admonition のアイコンと色
nav: <§1.3>
```

言語ごとの設定（`docsmacro stage` が生成する。例は日本語）:

```yaml
INHERIT: ../../../mkdocs.yml
docs_dir: docs
site_dir: ../../html/ja                 # 英語は ../../html
site_url: https://<owner>.github.io/fastapi-go/ja/
edit_uri: edit/main/site/docs/ja/       # フォールバックのページは編集ボタンを出さない（overrides で page.meta.i18n_fallback を見る）
theme:
  language: ja
  custom_dir: ../../../overrides
plugins:
  - search:
      lang: [ja, en]
extra:
  alternate:
    - {name: English, link: https://<owner>.github.io/fastapi-go/, lang: en}
    - {name: 日本語, link: https://<owner>.github.io/fastapi-go/ja/, lang: ja}
nav: <セクション名を nav.tsv で置き換えた全体>
```

- ビルドの順序: 英語を先にビルドする（`site_dir` を掃除するため）。続いて他の言語を `html/<lang>/` へ。
- `docsmacro` は基本設定のうち `site_url` と `nav` の行だけを読む（YAML の全体は解析しない。nav は §1.3 の部分集合に限る）。生成する言語ごとの設定は単純な YAML なので、Go の文字列の組み立てで書ける。

### 3.4 Make のターゲット

| ターゲット | 内容 | 必要なもの |
|---|---|---|
| `make docs-check` | `go run ./tools/docscheck`（§5） | Go だけ。**`make verify` に含める**（`verify-quick` は `site/`・`examples/`・`compat/`・`docs/compat.md`・`docs/design/public-docs.md`・`tools/facadegen/api.txt` が変わったときに走らせる） |
| `make docs` | `docs-check` → `uv sync --locked`（`site/`）→ `go run ./tools/docsmacro stage` → 有効な言語ごとに `uv run --locked mkdocs build --strict -f site/build/stage/<lang>/mkdocs.yml`。出力は `site/build/html/` | Go、uv（Python は uv が用意する） |
| `make docs-serve` | `DOCS_LANG ?= en`。`docsmacro stage -lang $(DOCS_LANG) -watch` を裏で動かし（終了時に止める）、`mkdocs serve -f site/build/stage/$(DOCS_LANG)/mkdocs.yml --dev-addr 127.0.0.1:8008` | 同上 |
| `make docs-lock` | §3.2 の更新手順のうち `uv lock` | uv |
| `make docs-screenshots` | `uv run --locked --group screenshots python -I site/screenshots/run.py $(PAGE)`（§6.8）。CI では走らせない | uv、Playwright のブラウザ |

- `make docs` を `make verify` に入れない（Python と uv を要求しないため。`make compat` と同じく開発・CI 専用）。

### 3.5 GitHub Actions

`docscheck` は Go だけで動くので既存の `ci.yml` に入れ、Python を使うビルドと公開は新しい `docs.yml` に分ける。

- `ci.yml` に `docs-check` ジョブを足す（`actions/setup-go` で 1.25、`make docs-check`。パスの絞り込みはしない: 公開 API や `compat.md` の変更でも C06・C14 が変わるため）。
- `.github/workflows/docs.yml`（新規。P14-02）:

```yaml
name: Docs
on:
  pull_request:
    paths: [site/**, examples/**, compat/cases/**, compat/testdata/**, docs/compat.md, docs/benchmarks.md,
            docs/design/public-docs.md, tools/docsmacro/**, tools/docscheck/**, tools/internal/docsfmt/**,
            CHANGELOG.md, Makefile, .github/workflows/docs.yml]
  push:
    branches: [main]
    paths: <同じ>
  workflow_dispatch:
permissions:
  contents: read
concurrency:
  group: docs-${{ github.ref }}
  cancel-in-progress: true
jobs:
  build:
    # checkout → setup-go 1.25 → setup-python 3.12 → pip install uv==<版> → make docs
    # main への push のときだけ actions/configure-pages と actions/upload-pages-artifact（path: site/build/html）
  deploy:
    needs: build
    # P14-28 まで無効。P14-28 で `&& false` を消す（設定変更なので、コードの差分で残す）
    if: ${{ github.event_name != 'pull_request' && github.ref == 'refs/heads/main' && false }}
    permissions:
      pages: write
      id-token: write
    environment:
      name: github-pages
      url: ${{ steps.deployment.outputs.page_url }}
    concurrency:
      group: pages
      cancel-in-progress: false
    # actions/deploy-pages（id: deployment）
```

- アクションの版は既存の `ci.yml` と同じく major で書き、P14-02 の時点の最新の安定版を確認する（2026-12 時点の GitHub の文書の例は `configure-pages@v5`・`upload-pages-artifact@v4`・`deploy-pages@v4`）。
- 公開の有効化（P14-28）: リポジトリの Settings → Pages の source を GitHub Actions にする（リポジトリの設定なのでユーザーに依頼する）と、上の `&& false` を消すコミット。

### 3.6 バージョニングと URL

- v0.1.0 は単一の版（版の切り替えなし）。サイトは `main` を反映する。ヘッダの告知（`announce` ブロック）に「v1.0 までは API が変わりうる。リリースごとの変更は Release Notes」を出す（P14-04 が文言を書く）。
- `mike`（版ごとのサイト）は v1.0 か、最初の互換性を壊すリリースのときに検討する（Zensical では互換のフォークが要る点に注意。§3.8）。
- 公開 URL は GitHub Pages の既定（`https://<owner>.github.io/fastapi-go/`。D-075）。`site_url`・`repo_url` は go.mod の module パス `github.com/<owner>/fastapi-go` から決まる値と一致させ、C17 で検査する。

### 3.7 フッター・ライセンス表記・解析

- `copyright`（フッター）: 「Copyright © 2026 FastAPI Go contributors · Licensed under Apache-2.0 · FastAPI Go is an independent project and is not affiliated with FastAPI.」（文言の確定は §10.1 の確認事項）。
- 本文のライセンス: コードと同じ Apache-2.0（`LICENSE`）。`about/license.md` に LICENSE と NOTICE（参照した OSS と移植した資産）の要点とリンクを置く。
- mkdocs-material のフッターの「Made with Material for MkDocs」は既定のまま残す。
- アクセス解析・外部のウィジェットは入れない（Cookie の同意が不要で、プライバシーの説明も要らない）。

### 3.8 mkdocs-material の EOL と Zensical 互換の制約

mkdocs-material は 9.7.0（2025-11）で maintenance mode に入り、**2027-05-05 に EOL**（以降は修正が出ない）と告知している。後継の Zensical は `mkdocs.yml` を読み、テーマとほぼ全設定を引き継ぐが、任意の MkDocs プラグインは実行しない。FastAPI は既に Zensical に移行し、言語ごとのビルド（案 B）で運用している。

D-072（mkdocs-material）のとおり mkdocs-material で作り、移行を安くするために次の制約を守る（C17 で一部を検査する）。

1. プラグインは組み込みの `search` だけ（i18n・macros・redirects・mkdocstrings を使わない）。
2. 取り込みと多言語は Go の前処理（`docsmacro`）で行い、生成器に依存しない Markdown を出す。
3. テーマの上書きは `main.html` のブロック（`extrahead`・`announce`・`site_meta`）に限る。
4. Markdown の拡張は Python-Markdown と pymdownx の標準的なものに限る（§3.3）。
5. `INHERIT` の扱いは Zensical での確認事項とする（使えなければ `docsmacro` が完全な設定を書く。FastAPI は `yaml.dump` で完全な設定を書いている）。

移行の評価は新しいタスク（§8 の P14-33）で、EOL より前に行う。

---

## 4. コードと出力の取り込み

### 4.1 ディレクティブの文法

FastAPI の `{* ../../docs_src/body/tutorial001.py hl[2] *}`（markdown-include-variants）に形を合わせ、Go 向けに次のように定める。

```
directive  = indent "{*" SP target { SP option } SP "*}" EOL      ; 1 行に 1 つ。行頭の空白（リストの中の字下げ）は許す
target     = file-path | "@" builtin
file-path  = リポジトリのルートからの相対パス（".." と絶対パスは不可）。許すルートは
             "examples/"（examples/_compat/testdata/golden/ を含む）、"compat/testdata/golden/"、
             "snippets/"（site/snippets/<lang>/ に解決する。§4.5）、"docs/benchmarks.md"、"CHANGELOG.md"
builtin    = "fastapi" | "matrix"                                   ; §4.5
option     = name "[" value "]"
name       = "region" | "hl" | "title" | "lang" | "full"            ; コード
           | "case" | "show" | "headers" | "path"                   ; golden（§4.4）
value      = item { "," item }                                       ; title だけは "\"…\""（"]" を含めない）
```

- FastAPI と違い、パスはページからの相対ではなく**リポジトリのルートからの相対**にする（英語版と日本語版で同じ行になり、C15 の構造検査が単純になる）。
- FastAPI の `ln[...]`（ファイルの行番号で範囲を選ぶ）は**採らない**。行番号は example の編集でずれるので、範囲は名前付きの区間（`region`）で選ぶ。

| オプション | 意味 | 既定 |
|---|---|---|
| `region[a,b]` | `//docs:start a` 〜 `//docs:end a` の区間（§4.2）。複数を書くと順に連結し、間に省略の行（Go なら `// ...`）を挟む | ファイル全体（マーカーの行は除く） |
| `hl[2,5:7]` | 強調する行。**表示する断片の中での 1 始まりの行番号**（省略の行は数えない）。`docsmacro` が出力の行番号に直して `hl_lines` にする。FastAPI（markdown-include-variants）の `hl` は元のファイルの行番号だが、区間で選ぶ本方式では断片の中の番号のほうがずれにくい | なし |
| `title["routers/items.go"]` | コードブロックの表題（pymdownx.highlight の `title`） | なし（複数ファイルを見せるときは付ける） |
| `lang[go]` | コードブロックの言語 | 拡張子から（`.go`→go、`.json`→json、`.yaml`→yaml、`.toml`→toml、`.proto`→proto、`.graphql`→graphql、`.html`→html、`.sh`→sh、`Dockerfile`→dockerfile、`.txt`→text） |
| `full[true]` | 断片の下に、ファイル全体（マーカーの行を除く）を折りたたみ（`/// details \| Full file`）で付ける（FastAPI の Full file preview に相当） | なし |

断片の字下げは、区間の共通の先頭の空白を取り除いて揃える（関数の中の区間でも左端から表示する）。区間の先頭と末尾の空行は除く。タブはそのまま出す（Go のコードは gofmt のタブ）。

### 4.2 マーカーコメント

```go
// Item is the request body.
//
//docs:start item
type Item struct {
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tax   *float64 `json:"tax"`
}

//docs:end item
```

- 書式: `//docs:start <name>` と `//docs:end <name>`。`//` の後に空白を入れない（Go の**ディレクティブ**の形 `//[a-z0-9]+:[a-z0-9]`）。名前は `[a-z0-9][a-z0-9-]*`。マーカーは単独の行に置く（行頭の字下げは可）。
- ディレクティブの形にする理由（スパイクで確認。§4.7）: go/doc はディレクティブを doc コメントから除くので godoc に出ない。gofmt は doc コメントに付いたディレクティブを doc コメントの末尾（型の直前）へ移す。つまり doc コメント（Python の説明を含むことが多い）は自然に区間の外になる。doc コメントも見せたいときは、`//docs:start` の後に空行を入れてから doc コメントを書く。
- golangci-lint（本リポジトリの設定: govet、staticcheck、revive、gocritic の diagnostic・style）で指摘されない。
- Go 以外: YAML・シェル・Dockerfile・TOML は `#docs:start name`、HTML テンプレートは `<!--docs:start name-->`、proto・GraphQL の SDL は `//docs:start name`（GraphQL は `#docs:start name`）。`docs/benchmarks.md`・`CHANGELOG.md` は `<!--docs:start name-->`。
- 規則:
  - 同じファイルで同じ名前は 1 回だけ。区間は入れ子にしてよい（重なりは不可）。
  - テストファイル（`_test.go`）にも置いてよい（`tutorial/testing.md` などがテストを見せる）。
  - マーカーの追加・移動・削除は docs 担当が行ってよい。**それ以外の example の変更は impl に依頼する**（レビューで差分がマーカーの行だけであることを確かめる: `git diff -- examples | grep '^[+-][^+-]' | grep -v 'docs:'` が空）。

### 4.3 例: 複数ファイルと強調

```markdown
{* examples/body/main.go region[item] *}

{* examples/body/main.go region[tutorial001] hl[3:5] *}

{* examples/bigger-applications/routers/items/items.go region[router] title["routers/items/items.go"] *}
```

展開の結果（`docsmacro` が出す Markdown）:

````markdown
```go hl_lines="3 4 5"
func tutorial001() *fastapi.App {
	...
}
```
````

作者は `go run ./tools/docsmacro show examples/body/main.go region[tutorial001]` で、断片を行番号付きで見て `hl[...]` を決める。

### 4.4 出力の取り込み（golden）

出力（HTTP の応答、OpenAPI の抜粋）は手で書かない。参照実装の FastAPI と比較済みの `compat/testdata/golden/` から取り込む。

```markdown
{* compat/testdata/golden/body/001/responses.json case[only-required] *}

{* compat/testdata/golden/body/001/responses.json case[only-name] show[response] *}

{* compat/testdata/golden/body/001/openapi.json path[$.components.schemas.Item] *}
```

- `responses.json` の `case[name]`: 応答は `responses.json` の同名の要素、要求は対応する `scenario.json` の同名の要素から作る。対応は `<prefix>/testdata/golden/<page>/<variant>/responses.json` → `<prefix>/cases/<page>/<variant>/scenario.json`（`<prefix>` は `compat` か、compat に統合する前の golden を置く `examples/_compat`。後者は `examples/_compat/gen.py` が compat と同じ形式で作る）。
  - `show[request,response]`（既定は両方）。要求は `http` のコードブロックで「メソッド・パス（クエリ付き）・指定されたヘッダ・本文」（`json` は 1 行の JSON、`text` はそのまま、urlencoded の form は `a=b&c=d`、multipart は各パートの名前とファイル名の一覧）。表題は `Request`。
  - 応答は `http` のコードブロックで「`HTTP/1.1 <status> <reason>`・ヘッダ・空行・本文」。ヘッダは既定で `content-type` だけ、`headers[content-type,allow]` で選ぶ（`headers[*]` で全部）。JSON の本文は**キーの順序と数値の字面（`50.0` など）を保ったまま**4 スペースで整形する（`encoding/json` の `Decoder.Token` と `UseNumber` で走査する）。非 ASCII はエスケープしない。表題は `Response`。
  - **`skip` の付いた要求は取り込めない**（その golden は FastAPI Go の実際の応答と違う）。`docscheck` の C02 が理由を添えてエラーにする。
- `openapi.json` の `path[$.a.b]`: `known_openapi_diffs` と同じ JSONPath の部分集合（`$`、`.key`、`[n]`）で部分木を選び、`json` のコードブロックで出す（キー順を保つ）。選んだ部分木が同じ variant の `known_openapi_diffs` のどれかと重なれば（前方一致）エラーにする。
- Go 固有の章（GraphQL・gRPC・CLI）など Python の golden が無い出力は、example のテストが `-update` で書く golden（`examples/<x>/testdata/`）を同じディレクティブで取り込む（`responses.json` は compat と同じ形式にする。テキストは `lang[text]` でそのまま）。
- 出力が 60 行を超えるブロックは `docscheck` が警告する（`path` で絞る）。

### 4.5 組み込みディレクティブとスニペット

- `{* @fastapi *}`: 「FastAPI との違い」節の先頭行（§6.7）。ページのパス（P-1 により compat.md §3 のパスと同じ）から行を引き、次を出す。
  - en: `Corresponding FastAPI page: [tutorial/body](https://fastapi.tiangolo.com/tutorial/body/) · Status: **Compatible**`（状態は compat.md の「状態」列を下の表で英語にしたもの。`compatibility/index.md#status` へのリンク付き）。
  - ja: `strings.tsv` の文言で同じ内容。
  - 状態の対応（`docsmacro` と `docscheck` が持つ表。未知の値は C06 のエラー）:

    | compat.md の状態 | 表示 |
    |---|---|
    | 互換・完了 | Compatible |
    | 一部近似 | Compatible with approximations |
    | 一部未対応 | Partially supported |
    | 代替 | Alternative |
    | 非対応（理由付き） | Not supported |
    | 未着手 | Not verified yet |

  - 理由: 各ページに状態を手で書くと compat.md と食い違う。正（compat.md）から毎回生成する。
- `{* @matrix *}`: `compatibility/matrix.md` の表（FastAPI のページ → FastAPI Go のページ → 状態）を compat.md §3 の 99 行から生成する。compat.md の「備考」（日本語、内部向け）は出さない。
- `{* snippets/<name>.md *}`: 共有の断片（例: `constant-time-compare.md`＝資格情報の比較の注意、`run-the-example.md`＝example の実行方法）を Markdown としてそのまま挿入する。言語ごとに `site/snippets/<lang>/` → `site/snippets/en/` の順に探す。断片の中のディレクティブも展開する（1 段まで）。
- `{* docs/benchmarks.md region[results] *}`・`{* CHANGELOG.md region[…] *}`: 区間の Markdown をそのまま挿入する（`about/benchmarks.md` の数値と `release-notes.md` を正から写す。区間の中は言語に依存しない表や英語にする。§8 の P13-01・P14-25 への申し送り）。

### 4.6 展開の実装方針（`tools/docsmacro`）

mkdocs-macros（Jinja、Python）ではなく、**Go の前処理（stdlib のみ）**で展開する。

- 理由: (1) 言語ごとのビルド（§2.1）で staging が必要で、その工程で展開すれば生成器に依存しない（Zensical は macros の一部しか呼ばない）。(2) `examples/` と golden の解釈（Go のマーカー、`scenario.json` の `skip`、`known_openapi_diffs`、JSON のキー順と数値の字面）を、検査（`docscheck`）と同じコードで行える（`tools/internal/docsfmt`）。(3) Python の依存が増えない。
- トレードオフ: `mkdocs serve` の前に staging が要る（`-watch` の常駐。§3.4）。

コマンド:

| コマンド | 内容 |
|---|---|
| `docsmacro stage [-lang all\|en\|ja] [-out site/build/stage] [-watch] [-interval 500ms]` | §2.2 の 1〜5。`-watch` は `site/`・`examples/`・`compat/testdata/golden/`・`compat/cases/`・`docs/compat.md` を標準ライブラリのポーリングで監視し、変わったら staging し直す（`cmd/fastapi-go` のファイル監視と同じ方針） |
| `docsmacro langs` | 有効な言語のコードを 1 行ずつ出す（Makefile のループ用） |
| `docsmacro show <path> [region[...]]` | 断片を行番号付きで出す（`hl` を決めるため） |
| `docsmacro stamp <site/docs/ja/...md>` | 英語版の現在の `source_hash` を front matter に書く（§2.6） |
| `docsmacro readme [-check]` | `README.md` の `<!-- docsmacro:begin {* … *} -->` と `<!-- docsmacro:end -->` の間を、ディレクティブの展開結果で置き換える。区間の外は 1 バイトも変えない。`-check` は書かずに差分があれば終了コード 1（C18）。展開は `stage` と同じコード（`tools/internal/docsfmt`）を使う（`contributing-docs.md` §9.2・§10。D-119） |

- 展開に失敗したら（ファイルが無い、区間が無いなど）staging を失敗させ、`docscheck` と同じ文言を出す。
- 出力は決定的にする（同じ入力から同じバイト列）。
- README の方式（`contributing-docs.md` §9.2 の案 A）: README は GitHub と pkg.go.dev の読者向けに手で書く。Go のコードだけを `examples/quickstart` から `docsmacro readme` のマーカー区間に埋め込む。`site/docs/en/index.md` からは生成しない（`index.md` から変換する案は採らない。admonition・`{ #id }`・相対リンクの変換規則が増えるため）。

### 4.7 スパイクで確認したこと

スクラッチの module（Go 1.26.2、golangci-lint 2.11.4）で次を確かめた。

- `//docs:start item` を doc コメントの前に書くと、gofmt が doc コメントの末尾（`type Item` の直前）へ移し、間に `//` の行を入れる。空行で doc コメントと離した `//docs:start` は動かない。
- `go doc -all` はマーカーを表示しない（ディレクティブとして除かれる）。
- 関数の中の `//docs:start body` と行末の `//docs:` も、govet・staticcheck・revive・gocritic（diagnostic・style）で指摘 0 件。

---

## 5. `tools/docscheck`

### 5.1 入力・出力・終了コード

- 入力（すべてリポジトリ内。`.ref/` と Python は使わない）: `site/mkdocs.yml`（`site_url`・`repo_url`・`plugins`・`nav`）、`site/docs/**`、`site/i18n/**`、`site/snippets/**`、`site/docscheck/*`、`docs/compat.md` §3、本書の付録 A、`examples/**`、`compat/cases/**`・`compat/testdata/golden/**`、`tools/facadegen/api.txt`、公開サブパッケージの Go ソース（`go/parser`）、`go.mod`、`Makefile`、ルートの `README.md`・`CONTRIBUTING.md`・`SECURITY.md`・`CODE_OF_CONDUCT.md`・`CHANGELOG.md`（C18〜C20）。
- 使い方: `go run ./tools/docscheck [-root .] [-release] [-strict] [-lang en,ja] [-json] [page ...]`。
  - `page`（`site/docs/en/` からの相対パス）を渡すと、そのページに関する指摘だけを出す（リポジトリ全体の検査は行い、出力を絞る）。執筆の DoD（§6.9）で使う。
  - `-release`: 公開前の検査（P14-28）。stub のページ、状態が「未着手」のマトリクスの行をエラーにする。
  - `-strict`: 警告もエラーにする（執筆の DoD で対象ページに付けて使う。`make verify` と CI は既定のまま。古い翻訳の警告で無関係の変更を止めないため）。
- 出力: 1 件 1 行 `path:line: severity: [Cxx] message`（`severity` は `error`・`warning`・`info`）。最後に件数の要約。`-json` は同じ内容を JSON の配列で出す（ハーネス用）。
- 終了コード: 0 = エラーなし、1 = エラーあり、2 = 使い方の誤り・内部エラー。

### 5.2 検査の一覧

| ID | 名前 | 内容 | 重大度 | 失敗時の文言（例） |
|---|---|---|---|---|
| C01 | include | ディレクティブの文法、パスが許すルートの下にありファイルが存在する、`region` が定義されている、`hl` が断片の行数に収まる、オプション名が正しい | error | `include: region "tutorial9" not defined in examples/body/main.go (defined: imports, item, tutorial001)` / `include: hl[12] is outside the snippet (8 lines)` / `include: path must be under examples/, compat/testdata/golden/, snippets/, docs/benchmarks.md or CHANGELOG.md` |
| C02 | golden | `case` が `responses.json` と `scenario.json` の両方にある、`skip` でない、`path` が存在し `known_openapi_diffs` と重ならない、出力が 60 行以内 | error（60 行は warning） | `golden: case "only-requird" not found in compat/testdata/golden/body/001/responses.json (did you mean "only-required"?)` / `golden: case "repeat-bad" is skipped in compat/cases/extra-data-types/001/scenario.json (…); its golden is not what FastAPI Go returns` / `golden: $.components.schemas.Item overlaps a known OpenAPI difference ($.components.schemas.Item.properties.tags.uniqueItems)` |
| C03 | links | Markdown と HTML のリンク: `.md` への相対リンクが同じ言語の木（無ければ英語）に解決する、アンカーが明示の id として存在する、サイトの絶対パス（`/tutorial/body/`）と `.html` を使わない、`<repo_url>/blob/main/` と `/tree/main/` のリンク先がリポジトリに存在する、リンクの文字列が `here`・`click here`・`this` でない | error | `link: target not found: ../tutorial/bodyy.md` / `link: anchor #requst-body not found in tutorial/body.md` / `link: use a relative link to a .md file, not the site path /tutorial/body/` / `link: docs/compat.mdx does not exist in the repository` |
| C04 | nav | nav が §1.3 の部分集合で書かれている、各エントリのファイルが存在する、重複がない、`site/docs/en/` の全 `.md` が nav にある（`snippets/` は docs の外なので対象外） | error | `nav: site/docs/en/tutorial/foo.md is not in nav` / `nav: entry tutorial/foo.md does not exist` / `nav: unsupported YAML at site/mkdocs.yml:120 (use "- path.md" or "- Section Title:" with a nested list)` |
| C05 | pages | 付録 A の表（§A.0 の書式）を読み、ID が一意、ID の書式が正しい、Path の集合と nav のページの集合が一致、`Task` が `P14-` の ID | error | `pages: tutorial/foo.md is in nav but has no row in docs/design/public-docs.md appendix A` / `pages: row T07 (tutorial/bod.md) is not in nav` / `pages: duplicate ID T07` |
| C06 | compat | compat.md §3 の全行（T01〜T51、A01〜A36、H01〜H12）について、同じパスのページがあり nav に載り付録 A の ID と一致する。状態が既知の値。マトリクスの `index.md` 以外のページに `## Differences from FastAPI { #differences-from-fastapi }` 節があり、その先頭に `{* @fastapi *}` がある（マトリクスの `index.md` は `{* @fastapi *}` だけ必須）。マトリクス外のページは、付録 A の `Differences` 列が `—` でない行だけ節が必須（`{* @fastapi *}` は不要）。stub のページは対象外。`-release` では「未着手」をエラー | error | `compat: T07 tutorial/body.md has no page at site/docs/en/tutorial/body.md` / `compat: tutorial/body.md lacks the "Differences from FastAPI" section` / `compat: unknown state "…" for T07 in docs/compat.md; add it to the status table (public-docs.md §4.5)` |
| C07 | examples | (a) `examples/` の各ディレクトリ（`_` で始まるもの＝`examples/_compat` などは除く）がどこかのページから取り込まれている（許可リスト `site/docscheck/unreferenced-examples.txt` に理由付きで載せたものを除く）、(b) 付録 A の `Examples` に挙げた example を、そのページが取り込んでいる（stub のページは除く）、(c) 定義した区間がどこかで使われている | (a)(b) error、(c) warning | `examples: examples/foo is not included by any page (list it in site/docscheck/unreferenced-examples.txt with a reason if intended)` / `pages: row T07 lists examples/body but tutorial/body.md does not include it` / `examples: region "old" in examples/body/main.go is never included` |
| C08 | headings | ファイルの先頭（front matter の後）に `# ` が 1 つだけ、見出しの段を飛ばさない、h2〜h4 に明示の id があり `[a-z0-9-]+` で一意、h5 以下を使わない | error | `heading: expected exactly one "# " heading at the top, found 2` / `heading: "## Run it" has no explicit id; add "{ #run-it }"` / `heading: level jumps from h2 to h4` |
| C09 | code | フェンスに言語がある、言語が許可リスト（`go`・`sh`・`text`・`json`・`http`・`yaml`・`toml`・`proto`・`graphql`・`dockerfile`・`html`・`diff`・`mermaid`・`python`）にある、手書きの `go` ブロックがない（許可リスト `site/docscheck/allow-go-blocks.txt` を除く）、`python` ブロックは「違い」の節・`/// fastapi` の中・`migration/`・`learn/python-to-go.md` に限る、フェンスの対応が取れている | error（`python` が 15 行超は warning） | `code: fenced block has no language` / `code: language "golang" is not allowed (use go)` / `code: hand-written Go block; include it from examples/ ({* examples/... *})` / `code: Python block outside a FastAPI comparison` |
| C10 | glossary | 用語集（`about/glossary.md` の表）の「Avoid」列の語が、コードとインラインコードの外で使われていない（「違い」の節・`/// fastapi`・`migration/`・`learn/python-to-go.md`・用語集では Python の用語を許す） | error | `glossary: avoid "golang"; use "Go"` / `glossary: avoid "decorator" outside FastAPI comparisons; use "registration function"` |
| C11 | style | `site/docscheck/style.tsv` の禁止表現（英語）。絵文字、旧来の admonition の書式（`!!! note`） | warning（絵文字と `!!!` は error） | `style: avoid "simply" (just state the step)` / `style: use "/// note" blocks, not "!!! note"` |
| C12 | images | 画像に alt がある、パスが相対、ファイルが存在する、形式が png・svg・webp、サイズが 300 KB 以下（200 KB 超は warning） | error | `image: missing alt text` / `image: site/docs/en/img/tutorial/body/image01.png is 512 KB (limit 300 KB)` |
| C13 | front matter | ファイルの先頭に 1 つだけ、キーの重複がない、キーが許可リスト（`stub`・`source_hash`・`description`・`search`・`hide`）にある、`source_hash` は日本語版だけ | error | `front matter: duplicate key "stub"` / `front matter: unknown key "foo"` |
| C14 | reference | `tools/facadegen/api.txt` の全名が `reference/` のページにインラインコード `fastapi.<Name>` として載る。公開サブパッケージ（`schema`・`openapi`・`security`・`middleware`・`staticfiles`・`templating`・`fastapitest`・`settings`・`uvicorn`、実装後は `graphql`・`grpcx`・`telemetry`）のトップレベルの公開識別子が `reference/<pkg>.md` に `<pkg>.<Name>` として載る | error（該当する `reference/` のページが stub の間は warning） | `reference: fastapi.WaitBackground (tools/facadegen/api.txt) is not documented under reference/` / `reference: schema.Union3 is not documented in reference/schema.md` |
| C15 | i18n | §2.6 の表 | §2.6 | `i18n: ja/tutorial/body.md has no English source` / `i18n: ja/tutorial/body.md: includes differ from the English page at line 12 (expected {* examples/body/main.go region[item] *})` / `i18n: ja/tutorial/body.md is outdated (source_hash 1a2b3c4d5e6f != 0f1e2d3c4b5a); update it and run "go run ./tools/docsmacro stamp"` |
| C16 | stub | `stub: true` のページ | info（`-release` で error） | `stub: tutorial/body.md is still a stub` |
| C17 | config | `site_url`・`repo_url` が go.mod の module パスと一致、`plugins` が `search` だけ、基本設定にパスの設定（`docs_dir`・`site_dir`・`custom_dir`）と `INHERIT` がない | error | `config: site_url must be https://<owner>.github.io/fastapi-go/ (go.mod: github.com/<owner>/fastapi-go)` / `config: plugin "macros" is not allowed (only search; public-docs.md §3.8)` |
| C18 | readme | `README.md` の `<!-- docsmacro:begin {* … *} -->` と `<!-- docsmacro:end -->` の間が、ディレクティブの展開結果と一致する。ディレクティブの文法と取り込みのルートは §4.1 と同じ（C01 の検査をそのまま適用）。begin と end の対応、入れ子の禁止（`contributing-docs.md` §10） | error | `readme: README.md:42: the block differs from {* examples/quickstart/main.go region[app] *}; run "go run ./tools/docsmacro readme"` |
| C19 | internal-ids | 公開ページとルートの公開ファイルに、内部の ID（`D-xxx`・`Pnn-nn`・`PH-nn`・`Q-nn`・`R-nn`）、設計書の判断の記号（`L-5`・`G-4`・`U-1` など）、運用の用語（`T1`〜`T3`・`R0`〜`R2` の語）を書かない。対象は `site/docs/**`（`reference/` の生成領域と HTML コメントを除く）、`README.md`、`CONTRIBUTING.md`、`SECURITY.md`、`CODE_OF_CONDUCT.md`、`CHANGELOG.md` の `releases` 区間。コードブロックとインラインコードの外で検出する（`contributing-docs.md` §2.3・§10） | error（`T`・`R` の語は warning） | `internal-ids: contributing/release.md:31: internal ID "Q-17" in a public page; describe the decision instead (contributing-docs.md section 2.3)` |
| C20 | make-targets | 対象は `site/docs/**`、`README.md`、`CONTRIBUTING.md`。`sh` ブロックの行頭の `make <target>` と、インラインコードの `make <target>` の `<target>` が、`Makefile` の規則（`^[a-z][a-z-]*:`）として存在する（`contributing-docs.md` §10） | error | `make: contributing/setup.md:58: "make docs-build" is not a Makefile target (did you mean "docs"?)` |

- 解析の方針: Markdown の完全な構文解析はしない。フェンス（``` と ~~~、4 バッククォート）の内外を区別する行単位の走査と、リンク・画像・見出し・ディレクティブ・admonition の開始と終了（`///`）の正規表現で足りる範囲に限る（FastAPI の `doc_parsing_utils.py` と同じ粒度）。
- 付録 A の表の読み方: `<!-- docscheck:pages:begin -->` と `<!-- docscheck:pages:end -->` で囲んだ表をすべて読む（§A.0）。compat.md §3 は「### 3.1 tutorial」「### 3.2 advanced」「### 3.3 how-to」の表の `No` とパスの列を読み、`T`・`A`・`H` と 2 桁の番号で ID にする。

### 5.3 設定ファイル（`site/docscheck/`）

| ファイル | 書式 | 内容 |
|---|---|---|
| `unreferenced-examples.txt` | `examples/<dir><TAB># 理由` | ページから取り込まない example（例: ベンチマーク専用） |
| `allow-go-blocks.txt` | `<page path>:<line 付近の見出し id><TAB># 理由` | 手書きの `go` ブロックを許す箇所（原則として空。足すときはレビューで理由を確認する） |
| `style.tsv` | `phrase<TAB>suggestion<TAB>severity` | 英語の禁止表現（§6.1 の初期値） |

用語集の禁止語は `site/docs/en/about/glossary.md` の表を正とし、ここには写さない（§6.5）。

### 5.4 テスト

- 検査ごとに `tools/docscheck/testdata/<check>/{ok,ng}/` に最小のリポジトリの断片を置き、出力を `want.txt` と比べるテーブル駆動のテスト（`-update` で更新）。P14-02（P14-30）の DoD「各検査に正常・異常のテスト」に対応する。
- `tools/internal/docsfmt` のパーサ（ディレクティブ、nav、付録 A の表、compat.md §3、front matter）には fuzz テストを置く（`CLAUDE.md` §12 のパーサの規則）。
- 実データでの回帰: リポジトリ全体に対する `go run ./tools/docscheck` を `make verify` で走らせる。

---

## 6. 執筆規約

本節は P14-03 が `site/docs/en/contributing/writing-docs.md`（英語）に清書する元である。機械で検査できる規則は §5 の検査 ID を併記する。

### 6.1 文体（英語）

- FastAPI のトーンに倣い、簡潔で親しみやすく書く: 2 人称（you）、現在形、能動態、命令形の手順（`Create a file main.go:`）。1 文 1 内容、段落は 3〜4 文まで。
- 何をするかの前に、なぜ必要かを 1 文で書く（FastAPI の構成と同じ）。
- 米国式の綴り（`behavior`、`initialize`）、Oxford comma。
- 絵文字を使わない（FastAPI は使うが、翻訳と検索のノイズになるため。C11）。
- FastAPI のドキュメントの文章を逐語で写さない（構成と話の運びは倣ってよい）。Python のコード例は短く自分で書き（15 行まで）、`docs_src` から写さない（`CLAUDE.md` §12 のライセンスの規則）。
- 禁止表現の初期値（`style.tsv`。warning）: `simply`、`just`（「〜するだけ」の意味）、`obviously`、`of course`、`easy` / `easily`、`please note`、`in order to`（→ `to`）、`utilize`（→ `use`）、`e.g.`（→ `for example`）、`i.e.`（→ `that is`）、`etc.`。

### 6.2 見出し

- H1 はページに 1 つ（C08）。マトリクスのページは FastAPI と同じ Title Case（P-2）。h2〜h4 は Sentence case。
- h2〜h4 には明示の id（`## Run it { #run-it }`）。id は英語の見出しから作る小文字・数字・ハイフン。日本語版も同じ id を使う（§2.4、C08・C15）。
- h5 以下は使わない。

### 6.3 admonition

pymdownx.blocks の書式（FastAPI と同じ `/// type | Title` … `///`）を使う。`!!! note` は使わない（C11）。

| 型 | 使いどころ |
|---|---|
| `note` | 補足。読み飛ばしても先に進める |
| `tip` | 便利な書き方、近道 |
| `info` | 背景の説明（FastAPI の「Technical Details」は `/// info \| Technical details`） |
| `warning` | 間違えやすい点、互換性の注意 |
| `danger` | セキュリティ・データ消失に関わる注意（資格情報の比較、秘密のログ出力、上限の既定値） |
| `details` | 折りたたみ（長い出力、全体のファイル） |
| `fastapi`（独自） | その場の「FastAPI ではこう書く」の短い比較。表題は既定で `FastAPI`。Python のコードを置いてよい（C09） |

`fastapi` 型の色とアイコンは `site/docs/en/css/custom.css` で定める（mkdocs-material の独自 admonition の方法）。

### 6.4 コードブロック

- Go のコードは `examples/` から取り込む（§4、C09）。手書きのコマンドは `sh` ブロックにプロンプト（`$ `）を付けずに書く（コピーしやすくするため）。コマンドの出力を見せるときは別の `text` ブロックにする。
- HTTP の応答と OpenAPI は golden から取り込む（§4.4）。
- 言語の指定は必須（C09）。

### 6.5 用語

- API 名は等幅でパッケージ名を付ける: `fastapi.Get`、`fastapi.NewHTTPException`、`schema.Union2`、`uvicorn.Main`。メソッドは `(*fastapi.App).Build` か `app.Build()`。タグは `` `query:"q"` ``、タグのキーだけなら `query` タグ。
- 用語集（`site/docs/en/about/glossary.md`。P14-03）は次の書式の表を持ち、`<!-- docscheck:glossary:begin -->`〜`end` で囲む。docscheck（C10）は「Avoid」列を読む。

  | Term | Meaning | FastAPI / Python | Avoid | Japanese |
  |---|---|---|---|---|
  | handler | ルートに登録する関数 `func(ctx context.Context, in In) (Out, error)` | path operation function | path operation function, view function | ハンドラ |
  | path operation | パスと HTTP メソッドの組（OpenAPI の operation） | path operation | endpoint（API 全体を指すとき以外） | パスオペレーション |
  | registration function | `fastapi.Get` などルートを登録する関数 | decorator | decorator | 登録関数 |
  | input struct | ハンドラの `In` 型 | function parameters | | 入力 struct |
  | response model | ハンドラの `Out` 型 | `response_model` | | レスポンスモデル |
  | struct tag | フィールドのタグ | `Query()`, `Path()`, `Field()` | | struct タグ |
  | provider | 依存を作る関数（`fastapi.Provide`） | dependable | dependable | プロバイダ |
  | Go | 言語名 | | golang, GoLang | Go |
  | FastAPI Go | 本プロジェクト名（文中） | | FastAPI-Go, Fastapi Go, fastapi-go（CLI とモジュール名を除く） | FastAPI Go |
  | struct | データの型 | Pydantic model, dataclass | Pydantic model（比較の外で） | struct |
  | goroutine | | coroutine, `async def` | coroutine | goroutine |

  初期の行は上のとおり。P14-03 が全体を書く（日本語の列は P14-29 の訳語の統一に使う）。

### 6.6 リンク

- サイト内: ページからの相対パスで `.md` を指す（`../tutorial/body.md#run-it`）。サイトの絶対パスと `.html` は使わない（C03）。
- API: pkg.go.dev（`https://pkg.go.dev/github.com/<owner>/fastapi-go#Get`、サブパッケージは `…/fastapi-go/schema#Union2`）。ページで初出の主要な API にだけ付ける。
- FastAPI: `https://fastapi.tiangolo.com/<path>/`（`{* @fastapi *}` が自動で出すので、本文で重ねて書かない）。
- 内部文書: `https://github.com/<owner>/fastapi-go/blob/main/<path>`（§7）。リンク文字列の後に `(Japanese)` を付ける。C03 がリポジトリ内の存在を検査する。
- リンク文字列は行き先を表す語にする（`here` は不可。C03）。

### 6.7 「Differences from FastAPI」節の標準書式

マトリクスのページ（`index.md` を除く）と、付録 A の `Differences` 列が `—` でないマトリクス外のページ（`learn/go-types.md`・`learn/concurrency.md`・`install.md`・`cli/index.md`・`editor-support.md` など）の**末尾**に置く（C06）。マトリクスのページで違いが書き方だけなら、`{* @fastapi *}` の後に「挙動の違いはない」旨の 1 項目を書く。マトリクス外のページには `{* @fastapi *}` を置かない（compat.md に行が無いため）。

```markdown
## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **Declaring the body.** FastAPI reads a parameter typed as a Pydantic model. FastAPI Go reads the struct field tagged `body:""`.
* **Optional fields.** A field that accepts `None` in Python is a pointer (`*string`) in Go.
* **Large integers.** Go's `int` is 64-bit, so a path value such as `12345678901234567890` is a validation error (422), not a valid number.

See also: [Intentional differences – Parameters and body](../compatibility/differences.md#parameters-and-body).
```

- 箇条は「太字の短い見出し + 1〜2 文」。Python との書き方の違い（タグ・型・`error` を返す・goroutine）と、観測できる挙動の違い（compat.md の該当節の要約）を分けて書く。
- 状態が「Compatible」で違いが書き方だけなら、箇条は書き方の違いだけでよい。「Not supported」「Alternative」は最初の箇条に理由と代替手段を書く。
- 最後の行で `compatibility/differences.md` の該当節（P14-18 が節ごとに id を付ける）にリンクする。内部の `docs/compat.md` には直接リンクしない（英語の読者のため。`compatibility/` から原文へリンクする）。
- 本文中の局所的な比較は `/// fastapi` admonition で書き、末尾の節に要点を重ねて書いてよい。

### 6.8 スクリーンショット

- 対象: Swagger UI（`/docs`）と ReDoc（`/redoc`）の画面。FastAPI の画像は使わず、自分の example から生成する（表示される title・パス・スキーマが本プロジェクトの example と一致するように）。
- 生成: FastAPI の `scripts/playwright/` に倣い、`site/screenshots/<page>/imageNN.py`（Playwright、uv の `screenshots` グループ。開発専用）が `go run ./examples/<x>` を空きポートで起動し、ビューポート 960×1080・ライトテーマで撮って `site/docs/en/img/<chapter>/<page>/imageNN.png` に保存する。`make docs-screenshots PAGE=<page>` で撮り直す。CI では撮らない（ブラウザの取得が重く、CDN の Swagger UI の版で見た目が変わるため。差分はレビューで見る）。
- 大きさ: 幅 960 px、1 枚 200 KB 以下を目安、300 KB を上限（C12）。日本語版は英語の画像を使う。
- 枚数は絞る（`index.md`・`tutorial/first-steps.md`・`tutorial/body.md`・`tutorial/metadata.md`・`tutorial/security/first-steps.md`・`how-to/configure-swagger-ui.md` 程度）。画像の代わりに golden の OpenAPI 抜粋で足りるなら画像を使わない。

### 6.9 ページごとの DoD

1. 付録 A に行があり、nav に載り、`site/docs/en/<path>` にある（C04・C05）。`stub` が外れている（C16）。
2. H1 の直後の 1〜2 文でページの目的を述べている。
3. Go のコードはすべて `examples/` の取り込みで、取り込んだ example のテストが通る（`make test`）。付録 A の `Examples` をすべて取り込んでいる（C07）。
4. 出力（HTTP・OpenAPI）は golden から取り込んでいる（§4.4）。
5. 事実（シグネチャ・既定値・挙動）がすべて付録 A の `Facts` の出どころ（`api.md`・godoc・`compat.md`・`examples/`）で裏付けられる。足りない事実は推測で書かず、`followups` に報告している。
6. 「Differences from FastAPI」節が §6.7 の書式である（C06）。
7. `docscheck -strict` がそのページについて 0 件、`make docs` が `--strict` で通る。
8. レビュー（review）で、example・godoc・compat との照合と英語の自然さ・用語の統一を確認している。セキュリティの記述（P14-08 ほか）は特に確認している。

---

## 7. コントリビューター向け文書と内部文書の関係（P14-19 の入口）

- 原則（D-071、`doc-structure.md` §2 の 3）: **内部文書を公開サイトに複製しない。** 公開ページは英語の要約と、原文（日本語）への GitHub の blob URL のリンクにする。サイトに写すのは、正から機械的に生成するもの（§4.5 の `@matrix`・`@fastapi`、benchmarks と CHANGELOG の区間）だけ。
- 内部文書はサイトでレンダリングしない（`site/docs/` へのコピー・symlink・取り込みをしない）。リポジトリにある文書は GitHub で既に公開されているので、リンクで足りる。
- 前提: **リポジトリは public である**（GitHub Pages を無料で使う条件で、private vulnerability reporting も public のリポジトリの機能。§10.1 で確認する）。

| 内部文書 | 公開サイトでの扱い | 主なリンク元（付録 A） |
|---|---|---|
| `CLAUDE.md` | 規約の正としてリンク。コーディング規約・依存ポリシーは英語で要約 | `contributing/coding-style.md`、`contributing/dependency-policy.md`、`contributing/ai-development.md` |
| `docs/design/architecture.md`・`layout.md` | 英語で要約し、図（mermaid）を描き直してリンク | `contributing/architecture/*`、`contributing/repository-layout.md` |
| `docs/design/api.md` | 公開 API の正。利用者向けの事実は各ページと `reference/` に書き、根拠としてリンクしない（利用者は godoc を見る）。コントリビューター向けにはリンク | `contributing/adding/public-api.md` |
| `docs/design/graphql.md`・`grpc.md`・`union.md` | 利用者向けは各章で説明（事実の出どころ）。設計の原文はコントリビューター向けにリンク | `contributing/architecture/*` |
| `docs/design/doc-structure.md`・本書 | 執筆の手順を英語で要約し、原文にリンク | `contributing/writing-docs.md` |
| `docs/compat.md` | `compatibility/differences.md` が英語で要約（節ごとに id）、`compatibility/matrix.md` は生成。原文にリンク | `compatibility/*`、`contributing/testing/compat.md` |
| `docs/reference/*.md` | 参照実装の調査ノート（日本語）としてリンクだけ | `contributing/testing/compat.md` |
| `docs/benchmarks.md` | 数値の区間を取り込み（§4.5）、再現手順は原文にリンク | `about/benchmarks.md`、`contributing/testing/benchmarks.md` |
| `docs/harness/*.md` | 開発の進め方（サブエージェント、フック、報告契約）を英語で 1 ページに要約し、原文にリンク | `contributing/ai-development.md` |
| `PLAN.md`・`docs/plan/*` | 要約しない。ロードマップと決定ログ（ADR）としてリンクだけ | `contributing/index.md`、`contributing/adding/decisions.md`、`about/history-design-future.md` |
| ルートの `README.md`・`CONTRIBUTING.md`・`SECURITY.md`・`CODE_OF_CONDUCT.md`・`CHANGELOG.md` | P14-25 が書く。`CONTRIBUTING.md` はサイトの `contributing/` へ誘導する。`release-notes.md` は `CHANGELOG.md` の区間を取り込む | — |

- リンクの書式は §6.6（`https://github.com/<owner>/fastapi-go/blob/main/<path>` + `(Japanese)`）。`main` のブランチを指す（リリースのタグを指すと、文書の修正が反映されない）。
- P14-19 で決めること（本書では決めない）: `contributing/` の各ページの見出しの構成、ルート直下の公開ファイルの内容（README を `index.md` から生成するか。§4.6 の `docsmacro readme` を用意しておく）、Issue/PR のテンプレート、行動規範の選定（Contributor Covenant など）、`management.md` 相当の内容。

---

## 8. タスクへの反映案

オーケストレータが `docs/plan/tasks-P14.md` ほかに反映する（本書では編集しない）。新しい ID は P14 の末尾の連番（P14-30〜）。

### 8.1 既存タスクの変更

| タスク | 変更 |
|---|---|
| P14-02 | 内容を本書に合わせる: `site/` の構成（§3.1）、`site/pyproject.toml`・`uv.lock`（§3.2）、`site/mkdocs.yml`（§3.3。nav は付録 A の順で全ページ）、全ページの stub（front matter `stub: true` と H1 だけ）、`site/i18n/`・`site/overrides/main.html`・`css/custom.css` の雛形、`tools/docsmacro`（§4.6 の stage・langs・show・stamp）と `tools/internal/docsfmt`、Make のターゲット（§3.4）、`docs.yml`（§3.5。deploy は無効）、`.gitignore` に `site/build/`。**`tools/docscheck` は新しい P14-30 に分ける**（P14-02 は L を超えるため）。DoD: 雛形のサイトが英語でビルドでき（`make docs`）、`docsmacro` のディレクティブ（§4.1〜§4.5）の展開にテスト（正常・異常、golden）がある |
| P14-03 | deps に P14-30 を足す（用語集の表を C10 が読むため）。内容に「§6 を `contributing/writing-docs.md` に清書」「用語集の表の書式は §6.5」を明記 |
| P14-04 | deps に P14-03、P14-31 を足す。`install.md` は FastAPI の `virtual-environments.md` の置き換え、`quickstart.md` は `examples/quickstart`（P14-31）を取り込む。README を `index.md` から生成するかは P14-19 の決定に従う |
| P14-05 | deps に P14-03、P14-31 を足す（`examples/learn-*` を取り込む） |
| P14-06 | 内容に `tutorial/index.md`（T26）を足す。`schema-extra-example`（T41）は deps に P14-32 を足す（example が無い）。各ページの deps は付録 A の `Depends` 列のとおり |
| P14-08 | 内容に `tutorial/security/index.md`（T44）を足す |
| P14-09 | `debugging` に debug モード（P12-04）を含め、deps に P12-04 を足す（P14-16 から移す）。`testing`・`debugging` の example は P12-05 の変更（下記）による |
| P14-10 | 内容に `advanced/index.md`（A10）を足す。`additional-responses`・`openapi-callbacks`・`openapi-webhooks`・`path-operation-advanced-configuration`・`advanced-python-types` は deps に P14-32 を足す |
| P14-11 | **`opentelemetry` を外す**（P14-16 へ。P14-16 だけが deps に P12-01 を持つため）。内容に `advanced/security/index.md`（A24）を足す。`settings` は `examples/settings`（P7-12 か P14-32）に依存 |
| P14-12 | 内容に `how-to/index.md`（H09）を足す。`testing-database`（H12）は deps に P14-32、`separate-openapi-schemas`（H11）は P4-06 |
| P14-13 | 内容を付録 A.5（Go 固有の `server-settings`・`logging`・`limits-and-timeouts`・`graceful-shutdown` を含む 12 ページ）に合わせる |
| P14-16 | **`advanced/opentelemetry.md`（A16）を足し**、「debug モード」を外す（P14-09 へ）。`editor-support.md` を明記 |
| P14-17 | DoD の「`tools/facadegen/surface.txt` から機械検査」を「`tools/facadegen/api.txt` と公開サブパッケージの公開識別子から機械検査（C14）」に改める（`surface.txt` は `core/…` の実装パッケージの公開面で、利用者向けの名前はルートの `api.txt` にあるため） |
| P14-18 | 公開版の互換性の章のパスを `compat/` から `compatibility/` に改める。`matrix.md` は `{* @matrix *}` で生成、`about/benchmarks.md` の数値は `docs/benchmarks.md` の区間の取り込み（§4.5） |
| P14-19 | 本書 §7 と付録 A.10 から始める。README の生成の採否、フッターの著作権表記（§3.7）を決める |
| P14-25 | README を `index.md` から生成するなら `docsmacro readme` と C18 を使う（例のコードを手書きしないため）。`CHANGELOG.md` に `release-notes.md` 用の区間マーカーを置く |
| P14-27 | `docs-smoke` に加え、`docscheck -release` を通すことを確認する |
| P14-28 | 前提に「リポジトリが public」を加える。手順: Pages の source を GitHub Actions に（ユーザーに依頼）、`docs.yml` の `&& false` を消すコミット、`docscheck -release` |
| P14-29 | §2.7 の手順（`languages.tsv`、`nav.tsv`・`strings.tsv`・告知、hreflang と noindex の上書き、`contributing/translations.md`） |
| P12-05 | agent を `impl→docs` にし、成果物を `examples/testing`・`examples/debugging`・`examples/async-tests`（テスト付き、マーカー付き）にする。文章は P14-09・P14-11 が書く（DoD の「ドキュメントを公開している」を「example とテストがある」に） |
| P5-09 | 移植するページに `additional-status-codes`・`response-directly`（P5-08 の範囲）を明記する（作業中の成果には既にある）。golden を `examples/_compat` に置いた分は、compat に統合するときに `{* … *}` のパスも直す（docscheck の C01 が検出する） |
| P4-06 | DoD に `examples/separate-openapi-schemas` を足す |
| P6-06 | 移植する example に `security-oauth2-scopes`・`authentication-error-status-code` を明記する |
| P7-12 | example のディレクトリ名を明記する（`static-files`・`templates`・`using-request-directly`・`wsgi`・`custom-request-and-route`。`behind-a-proxy` の proxy headers の部分は作成済みの `examples/proxy-headers`、`general` は文章だけ）。`frontend`（P7-08）と `settings`（P7-11）の example も足す |
| P9-06 | `examples/websockets`・`examples/testing-websockets` を足す |
| P12-01 | `examples/opentelemetry` を足す |
| P11-09 ほか | gRPC の章のために、標準モード（protoc）とコードファーストの example（`examples/grpc-*`）を P11 のどこかで用意する（P11-01 の設計で割り当てる） |
| P13-01 | `docs/benchmarks.md` の結果の表を `<!--docs:start results-->` の区間にし、言語に依存しない表にする（§4.5） |

### 8.2 新しいタスクの案

| ID 案 | 内容 | deps | agent | 粒度 |
|---|---|---|---|---|
| P14-30 | `tools/docscheck`（§5 の C01〜C17。C18 は P14-25）。`tools/internal/docsfmt` を P14-02 と共有。`make verify` と `ci.yml` に `docs-check`。DoD: 各検査に正常・異常のテスト、パーサの fuzz | P14-02 | impl | M |
| P14-31 | トップ・Quick Start・Go の基礎のための example: `examples/quickstart`（FastAPI の index の例に当たる `/` と `/items/{item_id}`）、`examples/learn-go-types`（struct タグ、ポインタと `Opt[T]`、ジェネリクスのハンドラ）、`examples/learn-concurrency`（ctx のキャンセル、BackgroundTasks、`ParallelDependencies` のオプトイン）。テストとマーカー付き | P14-01 | impl | S |
| P14-32 | 担当のないマトリクスのページの example と golden: `schema-extra-example`（T41）、`additional-responses`（A01）、`openapi-callbacks`（A14）、`openapi-webhooks`（A15）、`path-operation-advanced-configuration`（A17）、`advanced-types`（A04。`Opt[T]`・`schema.UnionN`・`schema.Enum`・独自型）、`testing-database`（H12）。可能なものは compat の golden と比較する | P4-07, P3-10 | test | M |
| P14-33 | Zensical への移行の評価（§3.8）: `INHERIT`・`extra.alternate`・pymdownx の互換、言語ごとのビルド、検索の日本語。移行するならユーザーに確認して手順を作る。mkdocs-material の EOL（2027-05-05）より前に | P14-28 | design | S |

任意（優先度は低い）:

- `examples/events` → `examples/lifespan`、`examples/testing-events` → `examples/testing-lifespan` に改名する（FastAPI は `advanced/events.md` を `advanced/lifespan.md` にリダイレクトしている。付録 A は現在の名前で書いた）。
- example の `main()` で variant を選べるようにする（現在は `tutorials["004"]` 固定。ページの「Run it」で `go run ./examples/body` 以外の variant を案内できない）。方式は impl が決める（`uvicorn.Main` のフラグと衝突しないこと）。

### 8.3 オーケストレータが反映する文書

- `CLAUDE.md` §4.2（`site/`、`tools/docsmacro`、`tools/docscheck`、`tools/internal/docsfmt`）、§11 のコマンド（`make docs`・`docs-serve`・`docs-check`）、§12 の依存ポリシーの表（`tools/docsmacro`・`tools/docscheck` は stdlib のみ。`site/` の Python は開発専用）。
- `docs/README.md` §1.2・§3 と `docs/design/README.md` に本書を載せる。

---

## 9. 決定ログへの追記案

| 案 | 決定 | 理由 / 備考 |
|---|---|---|
| D-076 | 公開サイトの構成を `docs/design/public-docs.md` §1 と付録 A のとおりとする。互換マトリクスの 99 ページは FastAPI と同じ相対パスに置き（Python 固有の話題も同じパスで代替か「対応しない」理由を書く）、FastAPI の章に Go 固有のページを足さない。Go 固有の章（graphql・grpc・cli）は高度なガイドの後、移行・互換性（`migration/`・`compatibility/`）はリファレンスの後のタブ。マトリクス外の FastAPI のページの扱いは §1.4 の表。ページの追加・移動は付録 A を先に直し、`docscheck` が nav・付録 A・compat.md §3 の一致を検査する | FastAPI の URL から対応ページに着け、マトリクスの網羅をパスの存在で機械検査できる。リダイレクト用のプラグインが要らない |
| D-077 | 多言語は言語ごとのビルド（FastAPI の `scripts/docs.py` と同じ方式）で行い、mkdocs-static-i18n は使わない。staging は `tools/docsmacro` が行い、英語を写して翻訳で上書きし、未翻訳ページは英語のまま告知と `noindex` を付け、古い翻訳（`source_hash` の不一致）には告知を付ける。言語の切り替えは mkdocs-material の `extra.alternate` と Stay on page。英語の h2〜h4 には明示の id を付け、日本語版も同じ id を使う。検索は言語ごとの索引（日本語は `lang: [ja, en]`）。翻訳の同期は構造の一致とハッシュで検査する。日本語は P14-29 で有効にする | mkdocs-material が言語ごとのプロジェクトを推奨し、FastAPI が同じ方式で運用している。static-i18n はフォールバックのページを判別できずバナーを出せず、Zensical はこのプラグインを実行しない |
| D-078 | ビルドの道具立て: `site/`（§3.1）、開発専用の Python 環境 `site/pyproject.toml` + `uv.lock`（mkdocs==1.6.1、mkdocs-material==9.8.2、Python 3.11 以上、`exclude-newer` で lock の日の 14 日前より新しい版を除く）、プラグインは組み込みの search だけ、基本設定と言語ごとの設定の 2 層（MkDocs の `INHERIT`）、`tools/docsmacro`・`tools/docscheck`（stdlib のみ）、`make docs`・`docs-serve`・`docs-check`・`docs-lock`・`docs-screenshots`。`docs-check` は `make verify` と `ci.yml` に入れ、Python を使うビルドは `docs.yml` に分ける。GitHub Pages へのデプロイは main への push で、P14-28 まで無効（ワークフローの `&& false`）。v1.0 まではサイトの版は 1 つ（`mike` は使わない） | Go の検証（`make verify`）に Python を持ち込まない。版の固定は「2 週間以上前の安定版」の規則を uv で機械的に効かせる |
| D-079 | コードの取り込みは `{* <repo-relative path> region[...] hl[...] title["..."] *}`（§4.1）で、範囲は `//docs:start <name>` / `//docs:end <name>`（Go のディレクティブの形）のマーカーで選ぶ（行番号の `ln[...]` は採らない）。`hl` は断片の中の行番号。出力は `compat/testdata/golden/` の `responses.json`（`case`、要求は `scenario.json`、`skip` は不可）と `openapi.json`（`path`、`known_openapi_diffs` と重なるものは不可）から取り込む。「違い」の状態行（`@fastapi`）と互換マトリクスの表（`@matrix`）は compat.md §3 から生成する。展開は Go の前処理（`tools/docsmacro`）で行い、mkdocs-macros は使わない。手書きの `go` ブロックは許可リストの箇所だけ | マーカーは godoc に出ず gofmt で doc コメントの外に移り、lint にも掛からない（スパイクで確認）。状態を正から生成して食い違いを防ぐ |
| D-080 | 執筆規約を §6 のとおりとする（英語の文体、Title Case の H1 と Sentence case の h2〜h4、明示の id、pymdownx.blocks の admonition と独自の `fastapi` 型、「Differences from FastAPI」節の標準書式と `{* @fastapi *}`、用語集の表の書式と禁止語、絵文字を使わない、FastAPI の文章とコードを写さない、スクリーンショットは自分の example から Playwright で生成して 300 KB 以下、ページごとの DoD） | P14-03 の清書と `docscheck` の C08〜C13 の元データ |
| D-081 | 内部文書は公開サイトに複製・レンダリングせず、英語の要約と GitHub の blob URL（`main`）へのリンクにする（§7 の表）。サイトに写すのは正から機械的に生成するものだけ。リポジトリは public を前提とする | 「正は 1 か所」（D-071、`doc-structure.md`）。リンク先の存在は C03 で検査する |
| D-082 | mkdocs-material の EOL（2027-05-05）を踏まえ、Zensical 互換の範囲で作る（プラグインは search だけ、取り込みと多言語は Go の前処理、テーマの上書きは最小限）。移行の評価は P14-33 で EOL より前に行う（生成器を変えるならユーザーに確認する） | mkdocs-material は 9.7.0 で maintenance mode、9.8.0 の CLI が EOL と Zensical を案内している。FastAPI は Zensical へ移行済み |

---

## 10. 未決事項とリスク

### 10.1 ユーザーの確認が要る事項（decisions_needed）

1. **mkdocs-material の EOL**: D-072 のとおり mkdocs-material 9.8 系で作り、Zensical への移行は P14-33 で EOL（2027-05-05）より前に評価する（推奨）。代案は最初から Zensical で作ること（FastAPI と同じ。ただし 0.0.x 系で設定キーの変化が速い）。
2. **リポジトリの公開**: サイトから内部文書へは GitHub の blob URL でリンクする（D-081）。GitHub Pages（無料）と private vulnerability reporting は public のリポジトリが前提なので、P14-28 までに public にする前提でよいか。
3. **フッターの著作権表記**: 「Copyright © 2026 FastAPI Go contributors · Licensed under Apache-2.0 · FastAPI Go is an independent project and is not affiliated with FastAPI.」でよいか（著作権者の表記と、FastAPI と無関係である旨の明記）。

### 10.2 リスク（risks.md への追記案）

| 案 | リスク | 影響 | 対策 |
|---|---|---|---|
| R-xx | mkdocs-material の EOL（2027-05-05）以降、セキュリティ修正が出ない | 静的サイトなので実行時の影響は小さいが、ビルドの依存（Jinja2、Pygments など）の脆弱性が残る | §3.8 の制約で Zensical 互換を保ち、P14-33 で移行を評価する |
| R-xx | 執筆担当（Haiku）が事実を推測で補う、または example と食い違う | 誤った API の説明が公開される | 事実の出どころを付録 A に固定し、コードと出力は取り込みだけにする。docscheck とレビュー（P14-26）で照合する |
| R-xx | 機能の実装が遅れたページ（状態が「未着手」）が v0.1.0 の時点で残る | 互換マトリクスの網羅（DoD）を満たせない | `docscheck -release` で検出し、P13-04 で「代替」「非対応（理由付き）」に確定させる。ページは理由を書いて公開する |
| R-xx | example の variant が 1 つの `main.go` に詰まっていて、ページの「Run it」が既定の variant しか動かせない | 読者が手元で試せない | §8.2 の任意のタスク（variant の選択）か、ページで `go test` での確認を案内する |

---

## 付録 A. ページ設計書（`docscheck` が読む）

### A.0 書式

- 各節の表は `<!-- docscheck:pages:begin -->` と `<!-- docscheck:pages:end -->` で囲む。`docscheck`（C05〜C07）は囲まれた表をすべて読む。表の中で `|` を使わない（区切りは `;` と `、`）。
- 列（見出しの文字列は変えない）:

| 列 | 内容 | 機械検査 |
|---|---|---|
| ID | マトリクスのページは compat.md §3 の番号（`T01`〜`T51`＝tutorial、`A01`〜`A36`＝advanced、`H01`〜`H12`＝how-to）。それ以外は `<2 文字>-<2 桁>`（`ST` はじめに、`LN` Go の基礎、`GQ` GraphQL、`GR` gRPC、`CL` CLI とツール、`DP` デプロイ、`RF` リファレンス、`MG` 移行、`CP` 互換性、`AB` About、`CT` コントリビューター） | 一意。マトリクスの ID は compat.md §3 の行と同じパス |
| Path | `site/docs/en/` からの相対パス。nav の順に並べる | nav のページの集合と一致（C05） |
| FastAPI | マトリクスのページは ID と同じ値。FastAPI のマトリクス外のページを置き換えたものはそのパス（§1.4）。Go 固有は `—` | マトリクスの ID と一致（C05） |
| Examples | 取り込む example のディレクトリ（`, ` 区切り）。まだ無いものは `Depends` に作るタスクを書く。無ければ `—` | stub でないページは、挙げた example をすべて取り込む（C07） |
| Facts | 事実の出どころ（`api.md` の節、godoc の識別子、`compat` は `docs/compat.md` の節、`D-xxx` は決定ログ） | — |
| Differences | 「Differences from FastAPI」節に書く要点。マトリクス外のページで `—` なら節を置かない | マトリクス外で `—` でなければ節が必須（C06） |
| Depends | 前提になる実装・テストのタスク（完了してから清書する） | — |
| Task | 執筆を担当する P14 のタスク | `P14-` で始まる |

### A.1 はじめに・Go の基礎

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| ST-01 | index.md | index.md | examples/quickstart | architecture.md §1（目的・成功の定義）; api.md §3、§2.5（`uvicorn.Main`）、§8.4（`/docs`・`/redoc`）; README の位置づけ（P14-25） | デコレータの代わりに登録関数; `go get` だけで依存が揃う（標準ライブラリのみのコア）; 単一バイナリ; 性能の主張は `docs/benchmarks.md` の数値だけ | P14-31 | P14-04 |
| ST-02 | features.md | features.md | — | architecture.md §1、§7; api.md §1（スパイクの検証）、§5、§8.3; graphql.md、grpc.md（初期設計。実装済みの範囲だけ書く） | 「Just Modern Python」→ 型・ジェネリクス・struct タグ; Starlette・Pydantic の機能の対応先（`internal/routing`・`schema`）; goroutine の並列はオプトイン | P14-31 | P14-04 |
| ST-03 | install.md | virtual-environments.md | — | `go.mod`（`go 1.25`、module パス）; CLAUDE.md §12（Go の版、依存ポリシー）; api.md §2 | venv・pip の代わりに Go のモジュール（`go mod init`、`go get`）; 追加の依存なし（拡張の `graphql`・`grpcx`・`telemetry` だけが外部依存） | — | P14-04 |
| ST-04 | quickstart.md | — | examples/quickstart | api.md §3、§2.5、§2.4（`fastapitest.New`）、§10 | — | P14-31 | P14-04 |
| ST-05 | learn/index.md | learn/index.md | — | 本書 §1.3 の nav | — | — | P14-04 |
| LN-01 | learn/go-types.md | python-types.md | examples/learn-go-types | api.md §1.1〜§1.4、§2.2（`Opt[T]`）、§4.1〜§4.2; architecture.md §6 | 型ヒント・`Annotated` → struct タグとジェネリクス; `X or None` → ポインタか `Opt[T]`; `BaseModel` → struct | P14-31 | P14-05 |
| LN-02 | learn/concurrency.md | async.md | examples/learn-concurrency | architecture.md §7; api.md §5.2.6（`ParallelDependencies`）、§6（Background）、§9; D-043、D-066 | `async def`/`def` の区別は無い（リクエストごとに goroutine）; threadpool 不要; 依存は既定で宣言順に逐次、並列はオプトイン; キャンセルは `context.Context` | P14-31 | P14-05 |
| LN-03 | learn/python-to-go.md | — | — | architecture.md §6（対応表）; api.md 付録 A | —（ページ全体が対応表） | — | P14-05 |
<!-- docscheck:pages:end -->

### A.2 チュートリアル（51 ページ。FastAPI の nav の順）

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| T26 | tutorial/index.md | T26 | — | api.md §2.5（`uvicorn.Main`）; examples の実行方法（`go run ./examples/<page>`） | `pip install "fastapi[standard]"` → `go get`; `fastapi dev` → `go run`（CLI は `cli/` へ） | P2-15 | P14-06 |
| T21 | tutorial/first-steps.md | T21 | examples/first-steps | api.md §3、§2.5、§8.4; godoc `fastapi.New`・`fastapi.Get`・`uvicorn.Main`; compat §4.46 | デコレータ → `fastapi.Get(app, path, h)`; ハンドラは `func(ctx, In) (Out, error)`; `/docs`・`/redoc`・`/openapi.json` は同じ | P2-15 | P14-06 |
| T31 | tutorial/path-params.md | T31 | examples/path-params | api.md §4.1（`path`）、§4.5、§2.2（`schema.Enum`）; compat §4.9、§4.22、§3.1 No.31 備考 | 型はタグと Go の型; `int` は 64 ビットで巨大整数は 422; `Enum` → `schema.Enum`; `{file_path:path}` は同じ | P2-15 | P14-06 |
| T34 | tutorial/query-params.md | T34 | examples/query-params | api.md §4.1（`query`）、§4.2（`default`・`required`）、§4.5; compat §4.22 | 省略可能はポインタか `Opt[T]`; 既定値は `default` タグ; bool の変換規則は同じ | P2-15 | P14-06 |
| T07 | tutorial/body.md | T07 | examples/body | api.md §4.1（`body`）、§4.5; compat §4.5、§4.22 | Pydantic モデルの引数 → `body:""` の struct フィールド; `None` を許すフィールドはポインタ | P2-15 | P14-06 |
| T33 | tutorial/query-params-str-validations.md | T33 | examples/query-params-str-validations | api.md §4.2; compat §4.8、§4.20 | `Query(max_length=...)` → 制約タグ; `pattern` は RE2; list のクエリは `[]string`; tutorial015 の乱択は再現しない | P2-15 | P14-06 |
| T30 | tutorial/path-params-numeric-validations.md | T30 | examples/path-params-numeric-validations | api.md §4.2（`ge`・`gt`・`le`・`lt`）; compat §4.20 | 引数の順序の工夫（`*`）は不要 | P2-15 | P14-06 |
| T32 | tutorial/query-param-models.md | T32 | examples/query-param-models | api.md §4.1、§4.3（extra の禁止）; compat §4.22、§3.1 No.32 備考 | モデルは struct を `query:""` で受ける; `date` は文字列の実装済み（P1-22。`Set`・`Date`・`TimeOfDay`・`Email`・`HTTPURL`） | P2-15、P1-22 | P14-06 |
| T04 | tutorial/body-multiple-params.md | T04 | examples/body-multiple-params | api.md §4.1（`body:"name,embed"`）、§4.5 | `Body(embed=True)` → `embed`; 単一の値の body | P2-15 | P14-06 |
| T03 | tutorial/body-fields.md | T03 | examples/body-fields | api.md §4.2 | `Field()` → タグ（`description`・`gt` など） | P2-15 | P14-06 |
| T05 | tutorial/body-nested-models.md | T05 | examples/body-nested-models | api.md §2.2、§4.2; compat §3.1 No.5 備考 | `set[str]` → `[]string`（`uniqueItems` なし）、`HttpUrl` → `url.URL` の実装済み（P1-22。`Set`・`Date`・`TimeOfDay`・`Email`・`HTTPURL`） | P2-15、P1-22 | P14-06 |
| T41 | tutorial/schema-extra-example.md | T41 | examples/schema-extra-example | api.md §4.2（`example`・`examples`）、§8.3（`ParameterExamples`・`BodyExamples`）; D-074 | `json_schema_extra`・`Field(examples=...)` → タグ; `openapi_examples` → オプション（タグは無い） | P14-32 | P14-06 |
| T19 | tutorial/extra-data-types.md | T19 | examples/extra-data-types | api.md §2.2; compat §3.1 No.19 備考 | `UUID`・`datetime`・`timedelta` などの対応表; 時刻だけの `time` は近似（P1-22）; `format` の位置の既知の差（P2-27） | P2-15、P1-22、P2-27 | P14-06 |
| T09 | tutorial/cookie-params.md | T09 | examples/cookie-params | api.md §4.1（`cookie`） | `Cookie()` → `cookie:"name"` | P2-15 | P14-06 |
| T25 | tutorial/header-params.md | T25 | examples/header-params | api.md §4.1（`header`）; compat §4.8、§4.10 | `_` → `-` はフィールド名から導いた名前だけ; 重複したヘッダは `[]string`; `Headers` の順序 | P2-15 | P14-06 |
| T08 | tutorial/cookie-param-models.md | T08 | examples/cookie-param-models | api.md §4.1、§4.3 | struct を `cookie:""` で受ける | P2-15 | P14-06 |
| T24 | tutorial/header-param-models.md | T24 | examples/header-param-models | api.md §4.1、§4.3; compat §4.8、§3.1 No.24 備考 | `extra_forbidden` のエラーの順序が違う（net/http がヘッダの到着順を保たない） | P2-15、P2-27 | P14-06 |
| T39 | tutorial/response-model.md | T39 | examples/response-model | api.md §3、§6、§8.2（`ResponseModel[T]`・`ResponseModelExclude…`）; compat §3.1 No.39 備考 | `response_model`・戻り値の注釈 → `Out` 型; `EmailStr` の検証は実装済み（P1-22。`Set`・`Date`・`TimeOfDay`・`Email`・`HTTPURL`） | P2-15、P1-22 | P14-06 |
| T20 | tutorial/extra-models.md | T20 | examples/extra-models | api.md §2.2（`schema.Union2`…）、§6; compat §4.19; D-073 | `Union` → `schema.UnionN`; モデルの継承 → struct の埋め込み; tutorial003（union の response model）は P1-19 | P2-15、P1-19 | P14-06 |
| T40 | tutorial/response-status-code.md | T40 | examples/response-status-code | api.md §6（ステータスの優先順位）、§8.2（`Status`） | `status_code=` → `fastapi.Status(...)`; `fastapi.status` → `net/http` の `http.StatusXxx` | P2-15 | P14-06 |
| T38 | tutorial/request-forms.md | T38 | examples/request-forms | api.md §4.1（`form`）、§4.5; compat §4.6、§4.29 | `Form()` → `form:"name"`; python-multipart は不要（自前の実装。python-multipart 0.0.37 に合わせる） | P5-09 | P14-06 |
| T36 | tutorial/request-form-models.md | T36 | examples/request-form-models | api.md §4.1、§4.3; compat §4.29 | struct を `form:""` で受ける | P5-09 | P14-06 |
| T35 | tutorial/request-files.md | T35 | examples/request-files | api.md §2.1（`UploadFile`）、§4.1（`file`）、§8.2（`SafeLimits`）; compat §4.6、§4.10、§4.29; D-069、D-073 | `UploadFile` → `*fastapi.UploadFile`（1 MiB を超えたら一時ファイル）; `Size` は実際のサイズ; 既定の上限は FastAPI と同じ無制限、`fastapi.SafeLimits()` を推奨 | P5-09、P5-11 | P14-06 |
| T37 | tutorial/request-forms-and-files.md | T37 | examples/request-forms-and-files | api.md §4.1; compat §4.29 | — | P5-09 | P14-06 |
| T23 | tutorial/handling-errors.md | T23 | examples/handling-errors | api.md §7; compat §4.30 | `raise HTTPException` → `return ..., fastapi.NewHTTPException(...)`; `@app.exception_handler` → `fastapi.ExceptionHandler[E]` | P2-15 | P14-06 |
| T29 | tutorial/path-operation-configuration.md | T29 | examples/path-operation-configuration | api.md §8.2（`Tags`・`Summary`・`Description`・`Deprecated`・`ResponseDescription`）; compat §3.1 No.29 備考 | デコレータの引数 → オプション; docstring は無いので `Description(...)`; `set` の近似 | P2-15、P1-22 | P14-06 |
| T18 | tutorial/encoder.md | T18 | examples/encoder | api.md §2.2（`schema.JSONable`）; godoc `fastapi.JSONableEncoder`; compat §4.5 | 戻り値はキーの順序を持たない map | P2-15 | P14-06 |
| T06 | tutorial/body-updates.md | T06 | examples/body-updates | api.md §2.2・§4.2（`Opt[T]`）; godoc `fastapi.ApplyPatch`・`fastapi.FieldsSet`; compat §4.39; D-068、D-074 | `model_dump(exclude_unset=True)` → `Opt[T]` と `fastapi.ApplyPatch`; 存在しない id は Python の `KeyError` と同じく 500 | P2-15 | P14-06 |
| T16 | tutorial/dependencies/index.md | T16 | examples/dependencies-index | api.md §5.1、§5.2; compat §4.24、§4.28 | `Depends(f)` → `fastapi.Provide` と `depends:""`; 依存は型で識別する | P3-10 | P14-07 |
| T12 | tutorial/dependencies/classes-as-dependencies.md | T12 | examples/dependencies-classes-as-dependencies | api.md §5.1（struct 依存） | クラス → struct 依存 | P3-10 | P14-07 |
| T17 | tutorial/dependencies/sub-dependencies.md | T17 | examples/dependencies-sub-dependencies | api.md §5.2（キャッシュ、`nocache`）; compat §4.28 | `use_cache=False` の対応 | P3-10 | P14-07 |
| T13 | tutorial/dependencies/dependencies-in-path-operation-decorators.md | T13 | examples/dependencies-in-path-operation-decorators | api.md §5.3、§8.2（`Dependencies`） | `dependencies=[Depends(...)]` → `fastapi.Dependencies(fastapi.Dep[T]())` | P3-10 | P14-07 |
| T15 | tutorial/dependencies/global-dependencies.md | T15 | examples/dependencies-global-dependencies | api.md §5.3、§8.2 | アプリ全体の `Dependencies` | P3-10 | P14-07 |
| T14 | tutorial/dependencies/dependencies-with-yield.md | T14 | examples/dependencies-with-yield | api.md §5.2.3〜§5.2.5; compat §4.35、§4.47; D-066、D-070 | `yield` → `Cleanup`（成否を `error` で受け取る）; スコープ（function・request・lifespan）; `max_concurrency` → `ProvideMaxConcurrency`・`DepMaxConcurrency` | P3-10 | P14-07 |
| T44 | tutorial/security/index.md | T44 | — | api.md §2.3、§5.4; compat §4.34 | — | P6-06 | P14-08 |
| T42 | tutorial/security/first-steps.md | T42 | examples/security-first-steps | api.md §2.3（`security.OAuth2PasswordBearer`）、§5.4; compat §4.44 | スキームは `security` パッケージの値; `Validate` で設定を検査 | P6-06 | P14-08 |
| T43 | tutorial/security/get-current-user.md | T43 | examples/security-get-current-user | api.md §5.4 | — | P6-06 | P14-08 |
| T46 | tutorial/security/simple-oauth2.md | T46 | examples/security-simple-oauth2 | api.md §2.3（`OAuth2PasswordRequestForm`、秘密の伏せ字）; compat §4.44、§4.45 | 資格情報の比較は `crypto/subtle.ConstantTimeCompare`（空文字の落とし穴）; 秘密をログに出さない | P6-06、P6-07 | P14-08 |
| T45 | tutorial/security/oauth2-jwt.md | T45 | examples/security-oauth2-jwt | api.md §2.3; compat §3.1 No.45 備考 | JWT とパスワードのハッシュは example の中の実装（`jwt.go`・`hash.go`）; 本番ではライブラリを選ぶ | P6-06 | P14-08 |
| T28 | tutorial/middleware.md | T28 | examples/middleware | api.md §9（`Middleware`・`HTTPMiddleware`）; compat §4.41; D-069 | `@app.middleware("http")` → `fastapi.HTTPMiddleware`; 任意の `func(http.Handler) http.Handler`; 後から足したものほど外側 | P7-12 | P14-09 |
| T10 | tutorial/cors.md | T10 | examples/cors | api.md §9; compat §4.48; godoc `middleware.CORS` | — | P7-12 | P14-09 |
| T48 | tutorial/sql-databases.md | T48 | examples/sql-databases | api.md §5.2.3、§5.2.4; compat §4.47 | SQLModel → `database/sql`; 接続プールは lifespan スコープの依存; example は独自の `go.mod` | P12-06 | P14-09 |
| T02 | tutorial/bigger-applications.md | T02 | examples/bigger-applications | api.md §3、付録 A.6（`APIRouter`・`IncludeRouter`）; compat §4.16 | モジュール → Go のパッケージ; `include_router` → `IncludeRouter` | P2-15 | P14-09 |
| T50 | tutorial/stream-json-lines.md | T50 | examples/stream-json-lines | api.md §6（`iter.Seq[T]`・`iter.Seq2[T, error]`） | ジェネレータ → `iter.Seq`; 背圧は producer goroutine | P5-05、P5-09 | P14-09 |
| T47 | tutorial/server-sent-events.md | T47 | examples/server-sent-events | api.md §6（`EventSourceResponse`） | keepalive と背圧の実装 | P5-06、P5-09 | P14-09 |
| T01 | tutorial/background-tasks.md | T01 | examples/background-tasks | api.md §6（Background）、§9; D-043 | 応答の後に追跡付きの goroutine で逐次実行; ctx はリクエストから切り離す; shutdown で待つ | P5-07、P5-09 | P14-09 |
| T27 | tutorial/metadata.md | T27 | examples/metadata | api.md §8.2（`Title`・`Version`・`DocsURL` ほか）、§8.4 | — | P2-15 | P14-09 |
| T22 | tutorial/frontend.md | T22 | examples/frontend | P7-08 の成果（`Frontend`） | `app.frontend()` → `Frontend` | P7-08、P7-12 | P14-09 |
| T49 | tutorial/static-files.md | T49 | examples/static-files | compat §4.15; godoc `staticfiles` | `embed.FS` を配信できる | P7-12 | P14-09 |
| T51 | tutorial/testing.md | T51 | examples/testing | api.md §2.4、§10; compat §4.36; D-064 | `TestClient` → `fastapitest.New(t, app)`; `pytest` → `go test`; lifespan は既定で動く | P12-05 | P14-09 |
| T11 | tutorial/debugging.md | T11 | examples/debugging | api.md §7（debug のトレースバック）; P12-04、P12-05 の成果 | エディタのデバッガ → Delve; debug モードのトレースバックとルート一覧 | P12-04、P12-05 | P14-09 |
<!-- docscheck:pages:end -->

### A.3 高度なガイド（36 ページ。FastAPI の nav の順）

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| A10 | advanced/index.md | A10 | — | 本書 §1.3 | — | — | P14-10 |
| A27 | advanced/stream-data.md | A27 | examples/stream-data | api.md §6（`StreamingResponse`） | — | P5-03、P5-09 | P14-10 |
| A17 | advanced/path-operation-advanced-configuration.md | A17 | examples/path-operation-advanced-configuration | api.md §8.2（`OperationID`・`IncludeInSchema`・`OpenAPIExtra`・`GenerateUniqueID`）、§8.3 | `openapi_extra` → `OpenAPIExtra`（deep merge）; operationId の導出 | P14-32 | P14-10 |
| A02 | advanced/additional-status-codes.md | A02 | examples/additional-status-codes | api.md §6 | `JSONResponse(status_code=...)` を返す → `Responder` を返す | P5-08、P5-09 | P14-10 |
| A21 | advanced/response-directly.md | A21 | examples/response-directly | api.md §6（`Responder`） | — | P5-08、P5-09 | P14-10 |
| A07 | advanced/custom-response.md | A07 | examples/custom-response | api.md §6、§8.2（`ResponseClass[R]`） | `response_class=` → `ResponseClass[R]()`; `ORJSONResponse` は非対応（deprecated。CLAUDE.md §1） | P5-08、P5-09 | P14-10 |
| A01 | advanced/additional-responses.md | A01 | examples/additional-responses | api.md §8.2（`Responses`・`ResponseSpec`）、§8.3; compat §4.33 | `responses=` の dict → `map[string]ResponseSpec`（キーはソート順。レベル間の順は FastAPI と同じ） | P14-32 | P14-10 |
| A20 | advanced/response-cookies.md | A20 | examples/response-cookies | api.md §6（注入した `*Response`）; compat §4.11 | `Partitioned` はどのランタイムでも使える | P5-08、P5-09 | P14-10 |
| A22 | advanced/response-headers.md | A22 | examples/response-headers | api.md §6 | — | P5-08、P5-09 | P14-10 |
| A19 | advanced/response-change-status-code.md | A19 | examples/response-change-status-code | api.md §6（ステータスの優先順位） | — | P5-08、P5-09 | P14-10 |
| A03 | advanced/advanced-dependencies.md | A03 | examples/advanced-dependencies | api.md §5 | 呼び出し可能なインスタンス → 値を持つプロバイダ | P3-10 | P14-11 |
| A24 | advanced/security/index.md | A24 | — | api.md §2.3 | — | P6-06 | P14-11 |
| A25 | advanced/security/oauth2-scopes.md | A25 | examples/security-oauth2-scopes | api.md §2.3（`SecurityScopes`、スコープは宣言で強制ではない）、§5.4; compat §4.44 | `Security(f, scopes=[...])` → `security:"scope"` タグと `fastapi.Security[T]` | P6-06 | P14-11 |
| A23 | advanced/security/http-basic-auth.md | A23 | examples/security-http-basic-auth | api.md §2.3（`HTTPBasic`）; compat §4.44、§4.45 | `secrets.compare_digest` → `crypto/subtle.ConstantTimeCompare` | P6-06 | P14-11 |
| A34 | advanced/using-request-directly.md | A34 | examples/using-request-directly | api.md §2.1、§4.1（注入型 `*fastapi.Request`）; compat §4.10 | ヘッダの順序、`QueryParams().Get` は最後の値 | P7-12 | P14-11 |
| A08 | advanced/dataclasses.md | A08 | examples/body, examples/response-model | api.md §2.2、§4.1 | 代替: Go の struct がそのままモデル（`BaseModel` も dataclass も無い） | P2-15 | P14-10 |
| A13 | advanced/middleware.md | A13 | examples/advanced-middleware | api.md §9; compat §4.48; godoc `middleware` | ASGI ミドルウェア → `func(http.Handler) http.Handler` | P7-12 | P14-11 |
| A29 | advanced/sub-applications.md | A29 | examples/sub-applications | api.md §3、付録 A.6（`Mount`）; compat §4.23 | マウントした `*fastapi.App` は独立した OpenAPI を持つ | P2-15 | P14-11 |
| A06 | advanced/behind-a-proxy.md | A06 | examples/proxy-headers | api.md §2.5（`RootPath`・`ForwardedAllowIPs`・proxy headers）; compat §4.21、§4.23 | proxy headers は信頼するプロキシからだけ受け入れる（`--forwarded-allow-ips`）; root_path の部分の example を P7-12 が足したら本行の Examples に加える | P7-12、P8-09 | P14-11 |
| A30 | advanced/templates.md | A30 | examples/templates | godoc `templating`（`html/template`、`TemplateResponse`、`url_for`） | Jinja2 → `html/template` | P7-09、P7-12 | P14-11 |
| A35 | advanced/websockets.md | A35 | examples/websockets | api.md §3（`WebSocketRoute`）、§9.1; compat §4.7 | Origin の検査が要る（cross-site WebSocket hijacking） | P9-05 | P14-11 |
| A12 | advanced/lifespan.md | A12 | examples/events | api.md §9（`Lifespan`）、§5.2.4; compat §4.41、§4.47; D-069、D-070 | async context manager → `fastapi.Lifespan(func(...) (State, ShutdownFunc, error))`; `on_event` は非対応（deprecated） | P7-10 | P14-11 |
| A16 | advanced/opentelemetry.md | A16 | examples/opentelemetry | api.md §2.6（`telemetry`）; telemetry.md（D-092・D-096・D-103。gRPC の新しい semconv、GraphQL の span）; compat §4.65 | コアは依存なしのインタフェース、OTel は `telemetry` パッケージ; 機密のクエリ値の伏せの範囲（大文字小文字を区別、`access_token`・`api_key` は伏せない）; 自動設定は既存の meter・logger provider を変えない; `Close` | P12-01 | P14-16 |
| A33 | advanced/testing-websockets.md | A33 | examples/testing-websockets | api.md §10、§9.1 | — | P9-06 | P14-11 |
| A32 | advanced/testing-lifespan.md | A32 | examples/testing-events | api.md §2.4、§10; D-064 | `with TestClient(app)` → `fastapitest.New` が既定で lifespan を起動 | P7-10 | P14-11 |
| A31 | advanced/testing-dependencies.md | A31 | examples/testing-dependencies | api.md §5.1（`Override`）、§10; compat §4.47 | `app.dependency_overrides[f] = g` → `fastapi.Override[T]` | P3-10 | P14-11 |
| A05 | advanced/async-tests.md | A05 | examples/async-tests | api.md §10; CLAUDE.md §12（`testing/synctest`、`-race`） | 代替: async のテストは不要。並行のテストは `t.Parallel`・`testing/synctest` | P12-05 | P14-11 |
| A26 | advanced/settings.md | A26 | examples/settings | godoc `settings.Load`; compat §4.18 | pydantic-settings → `settings.Load[T]()`（`.env` は Starlette の方言） | P7-11、P7-12 | P14-11 |
| A14 | advanced/openapi-callbacks.md | A14 | examples/openapi-callbacks | api.md §3（callback の式）、§8.2（`Callbacks`）、§8.3 | — | P14-32 | P14-10 |
| A15 | advanced/openapi-webhooks.md | A15 | examples/openapi-webhooks | api.md §2.1（`(*App).Webhooks`）、§8.3 | — | P14-32 | P14-10 |
| A36 | advanced/wsgi.md | A36 | examples/wsgi | api.md §3、付録 A.6（`Mount`）; compat §4.2 | 代替: WSGI の代わりに任意の `http.Handler`（chi・gin など）をマウント | P7-12 | P14-11 |
| A09 | advanced/generate-clients.md | A09 | examples/generate-clients | api.md §8.2（`GenerateUniqueID`）; P4-08 の成果 | — | P4-08 | P14-10 |
| A04 | advanced/advanced-python-types.md | A04 | examples/advanced-types | api.md §2.2（`Opt[T]`・`schema.Union2`〜`Union8`・`schema.Enum`）、§4.4（独自型）; compat §4.19、§4.39; D-073 | 代替: Python の型の話題を Go の型（ポインタと `Opt[T]`、ユニオン、enum、`UnmarshalText`）に置き換える | P14-32 | P14-10 |
| A11 | advanced/json-base64-bytes.md | A11 | examples/json-base64-bytes | api.md §2.2; P5-10 の成果 | `bytes` → `[]byte` | P5-10、P5-09 | P14-10 |
| A28 | advanced/strict-content-type.md | A28 | examples/strict-content-type | api.md §8.2（`StrictContentType`）; compat §4.22 | — | P2-07、P5-09 | P14-10 |
| A18 | advanced/request-body-limits.md | A18 | examples/request-body-limits | api.md §8.2（`MaxBodySize`・`MaxForm*`・`SafeLimits`）、§9; compat §4.41; D-069、D-073 | 既定は FastAPI と同じ無制限; Go 向けの opt-in `fastapi.SafeLimits()` | P5-02、P5-11 | P14-11 |
<!-- docscheck:pages:end -->

### A.4 GraphQL・gRPC・CLI とツール

GraphQL と gRPC の事実の出どころは、P10-01・P11-01 で確定する `graphql.md`・`grpc.md` である（現在は初期設計。実装されていない機能は書かない）。gRPC の example は暫定で `examples/unified`（P11-09）にしてある。標準モード（protoc）とコードファーストの example を P11-01 の設計で割り当てたら、本表の `Examples` を直す（§8.1）。

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| GQ-01 | graphql/index.md | — | examples/graphql | graphql.md §8; api.md §1.5、§2.6; D-007 | — | P10-10 | P14-14 |
| GQ-02 | graphql/schema.md | — | examples/graphql | graphql.md §8（型の対応、フィールド名の決め方、nullable） | — | P10-10 | P14-14 |
| GQ-03 | graphql/resolvers.md | — | examples/graphql | graphql.md §8（`graphql.Query`・`Mutation`・フィールドリゾルバ） | — | P10-10 | P14-14 |
| GQ-04 | graphql/dependencies-and-validation.md | — | examples/graphql | graphql.md §8（REST と同じ DI、制約タグの違反は `BAD_USER_INPUT`）; api.md §5 | — | P10-10 | P14-14 |
| GQ-05 | graphql/dataloader.md | — | examples/graphql | graphql.md §8（`graphql.NewLoader[K, V]`）; architecture.md §7 | — | P10-10 | P14-14 |
| GQ-06 | graphql/subscriptions.md | — | examples/graphql | graphql.md §8（`iter.Seq2`、graphql-transport-ws、SSE） | — | P10-10 | P14-14 |
| GQ-07 | graphql/graphiql-and-sdl.md | — | examples/graphql | graphql.md §8（GraphiQL、SDL のエクスポート）; P12-02（`fastapi-go sdl`） | — | P10-10、P12-02 | P14-14 |
| GQ-08 | graphql/limits.md | — | examples/graphql | graphql.md §8（深さ・複雑度の制限） | — | P10-10 | P14-14 |
| GQ-09 | graphql/with-rest.md | — | examples/graphql, examples/unified | graphql.md §8（`graphql.Mount`）; api.md §1.5 | — | P10-10、P11-09 | P14-14 |
| GR-01 | grpc/index.md | — | examples/unified | grpc.md §9; api.md §1.5; D-008 | — | P11-09 | P14-15 |
| GR-02 | grpc/code-first.md | — | examples/unified | grpc.md §9（`pb:"N"` は明示必須） | — | P11-09 | P14-15 |
| GR-03 | grpc/serving.md | — | examples/unified | grpc.md §9（同じポート、`Content-Type: application/grpc*`、専用ポート）; api.md §2.5; D-063（`uvicorn.HTTP2Requirer`） | — | P11-09 | P14-15 |
| GR-04 | grpc/streaming.md | — | examples/unified | grpc.md §9（unary・server-stream・client-stream・bidi） | — | P11-09 | P14-15 |
| GR-05 | grpc/dependencies-metadata-errors.md | — | examples/unified | grpc.md §9（`metadata` タグ、HTTPException と検証エラーの写像） | — | P11-09 | P14-15 |
| GR-06 | grpc/reflection-and-health.md | — | examples/unified | grpc.md §9（reflection、health、`.proto` のエクスポート）; P12-02（`fastapi-go proto`） | — | P11-09、P12-02 | P14-15 |
| GR-07 | grpc/unified-handlers.md | — | examples/unified | api.md §1.5; grpc.md §9（統一ハンドラ） | — | P11-09 | P14-15 |
| CL-01 | cli/index.md | fastapi-cli.md | examples/quickstart | cli.md §1・§2.2・§2.4（fastapi-cli の対応表。未確認の行は P14-16 で fastapi-cli の公開ドキュメントとソースで確認済み）; compat §4.66; architecture.md §6 | `fastapi` コマンド → `fastapi-go`（`go install` で入れる）; `pyproject.toml` の entrypoint の代わりにパッケージのパス | P12-02 | P14-16 |
| CL-02 | cli/dev-and-run.md | — | — | cli.md §2・§5（`FASTAPI_GO_DEBUG`）; P8-11 の成果（`dev` のリロード）; api.md §2.5; compat §4.66 | `dev` は debug を有効にする; `run` は `FASTAPI_GO_DEBUG` を取り除く; リロードは再ビルド | P12-02、P8-11 | P14-16 |
| CL-03 | cli/export.md | — | examples/unified | cli.md §4（隠しフラグ・マーカー・脅威モデル §4.5）; compat §4.66; D-104 | スキーマの書き出しコマンドは FastAPI に無い（スクリプトに相当） | P12-02 | P14-16 |
| CL-04 | cli/new.md | project-generation.md | — | cli.md §3（`new`） | テンプレートのリポジトリ → `fastapi-go new` | P12-02 | P14-16 |
| CL-05 | cli/vet.md | — | — | vet.md（検出する誤り、偽陽性を避ける方針、`pb` の規則は暫定）; cli.md §6; D-093 | 対応物は無い（FastAPI は引数名を Python が検査する） | P12-03 | P14-16 |
| CL-06 | editor-support.md | editor-support.md | — | vet.md; CLAUDE.md §12（gopls、`go vet`）; gopls の実測（signature・references・`structtag` の診断） | VS Code の FastAPI 拡張 → gopls と `fastapi-go vet` | P12-03 | P14-16 |
<!-- docscheck:pages:end -->

### A.5 デプロイ

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| DP-01 | deployment/index.md | deployment/index.md | — | architecture.md §1 | — | — | P14-13 |
| DP-02 | deployment/versions.md | deployment/versions.md | — | CLAUDE.md §12（Go の版）; 本書 §3.6; P14-23（リリースの方針） | pip のピン → `go.mod` の `require` と semver（v0 の間は minor で壊れうる） | P13-07 | P14-13 |
| DP-03 | deployment/https.md | deployment/https.md | — | api.md §2.5（TLS の設定）; compat §4.32; D-063 | HTTP/2 は TLS でも既定はオフ（uvicorn と同じ） | P8-07 | P14-13 |
| DP-04 | deployment/manually.md | deployment/manually.md | examples/first-steps | api.md §2.5（`uvicorn.Main`・`uvicorn.Run`）; P12-02（`fastapi-go run`） | `uvicorn main:app` → 自分のバイナリ（`uvicorn.Main(app)`）か `fastapi-go run` | P8-13、P12-02 | P14-13 |
| DP-05 | deployment/concepts.md | deployment/concepts.md | — | architecture.md §7（1 プロセスで全コア）; compat §4.43 | workers はマルチコアのためでなくプロセス分離のため | — | P14-13 |
| DP-06 | deployment/cloud.md | deployment/cloud.md | — | 特定のサービスは推奨しない（単一バイナリかコンテナで動く、という事実だけ書く） | — | — | P14-13 |
| DP-07 | deployment/server-workers.md | deployment/server-workers.md | — | reference/uvicorn.md §7; api.md §2.5（`Workers`）; architecture.md §7 | gunicorn は不要 | P8-13 | P14-13 |
| DP-08 | deployment/docker.md | deployment/docker.md | — | api.md §2.5（`--timeout-graceful-shutdown`）; compat §4.43 | 単一バイナリ、distroless、マルチステージのビルド | P8-13 | P14-13 |
| DP-09 | deployment/server-settings.md | — | — | api.md §2.5; reference/uvicorn.md §1; compat §4.21、§4.26、§4.2（不要な CLI オプション） | uvicorn の設定と CLI オプションの対応表（`--loop`・`--http`・`--interface` は不要） | P8-13 | P14-13 |
| DP-10 | deployment/logging.md | — | — | api.md §2.5; reference/uvicorn.md §8; compat §4.49 | uvicorn と同じログ形式、`--log-config` | P8-08 | P14-13 |
| DP-11 | deployment/limits-and-timeouts.md | — | — | api.md §2.5（`Limit*`・`ReadHeaderTimeout`）; compat §4.1、§4.21、§4.49 | `ReadHeaderTimeout` を既定 10 秒で設定（slowloris 対策。意図的な非互換） | P8-06 | P14-13 |
| DP-12 | deployment/graceful-shutdown.md | — | — | api.md §2.5、§6（Background を待つ）; compat §4.43; D-066 | シグナル、lame duck、BackgroundTasks の完了待ち | P8-04 | P14-13 |
<!-- docscheck:pages:end -->

### A.6 How-to（12 ページ。FastAPI の nav の順）

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| H09 | how-to/index.md | H09 | — | 本書 §1.3 | — | — | P14-12 |
| H07 | how-to/general.md | H07 | — | 本書 付録 A（各ページへのリンク集） | — | P7-12 | P14-12 |
| H10 | how-to/migrate-from-pydantic-v1-to-pydantic-v2.md | H10 | — | CLAUDE.md §1（非目標: Pydantic v1 互換）; compat §4.3 | 対応しない: Pydantic を使わないので移行は無い。FastAPI からの移行は `migration/` へ | — | P14-12 |
| H08 | how-to/graphql.md | H08 | — | graphql.md §8 | 代替: Strawberry などの外部ライブラリの代わりに同梱の `graphql` パッケージ（`graphql/` の章へ誘導） | P10-10 | P14-12 |
| H05 | how-to/custom-request-and-route.md | H05 | examples/custom-request-and-route | P7-12 の成果（ルートクラスによる拡張の代替手段）; compat §4.2 | 代替: `APIRoute` のサブクラスの代わりに P7-12 で決める手段 | P7-12 | P14-12 |
| H02 | how-to/conditional-openapi.md | H02 | examples/conditional-openapi | api.md §8.2（`OpenAPIURL` を空にすると無効）; godoc `settings.Load` | — | P4-05 | P14-12 |
| H06 | how-to/extending-openapi.md | H06 | examples/extending-openapi | api.md §8.4（`SetOpenAPIFunc`・`GenerateOpenAPI`）; compat §4.38 | `app.openapi = custom_openapi` → `app.SetOpenAPIFunc` | P4-05 | P14-12 |
| H11 | how-to/separate-openapi-schemas.md | H11 | examples/separate-openapi-schemas | api.md §8.2（`SeparateInputOutputSchemas`）; compat §4.4（Q-07）、§4.25; D-026 | — | P4-06 | P14-12 |
| H04 | how-to/custom-docs-ui-assets.md | H04 | examples/custom-docs-ui-assets | api.md §8.4; compat §4.38 | — | P4-04 | P14-12 |
| H03 | how-to/configure-swagger-ui.md | H03 | examples/configure-swagger-ui | api.md §8.2（`SwaggerUIParameters`）、§8.4 | — | P4-04 | P14-12 |
| H12 | how-to/testing-database.md | H12 | examples/testing-database | api.md §5.1（`Override`）、§10 | SQLModel のテスト用 DB → `database/sql` と `Override` | P14-32、P12-06 | P14-12 |
| H01 | how-to/authentication-error-status-code.md | H01 | examples/authentication-error-status-code | api.md §2.3（`NotAuthenticatedError`）; D-065 | サブクラスの代わりにスキームのフィールド `NotAuthenticatedError func() *HTTPException` | P6-06 | P14-12 |
<!-- docscheck:pages:end -->

### A.7 リファレンス

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| RF-01 | reference/index.md | reference/index.md | — | pkg.go.dev への導線（API リファレンスの正は pkg.go.dev）; D-060（`core/...` は実装パッケージ） | — | P13-07 | P14-17 |
| RF-02 | reference/fastapi.md | reference/fastapi.md | — | api.md §2.1; `tools/facadegen/api.txt`（C14） | — | P13-07 | P14-17 |
| RF-03 | reference/struct-tags.md | reference/parameters.md | — | api.md §4.1〜§4.4 | `Query()`・`Path()`・`Body()`・`Field()` → タグ | P13-07 | P14-17 |
| RF-04 | reference/options.md | — | — | api.md §8.1、§8.2 | — | P13-07 | P14-17 |
| RF-05 | reference/errors.md | reference/exceptions.md | — | api.md §7; `schema` のメッセージ表（godoc）; CLAUDE.md §10（422・404・405・413 の形式） | — | P13-07 | P14-17 |
| RF-06 | reference/fastapi-names.md | — | — | architecture.md §6; api.md §2（各表の FastAPI 列） | —（ページ全体が FastAPI の名前 → FastAPI Go の名前の対応表） | P13-07 | P14-17 |
| RF-07 | reference/schema.md | — | — | api.md §2.2; godoc `schema` | — | P13-07 | P14-17 |
| RF-08 | reference/openapi.md | reference/openapi/index.md | — | api.md §8.3、§8.4; godoc `openapi` | — | P13-07 | P14-17 |
| RF-09 | reference/security.md | reference/security/index.md | — | api.md §2.3; godoc `security` | — | P13-07 | P14-17 |
| RF-10 | reference/middleware.md | reference/middleware.md | — | godoc `middleware`; compat §4.48 | — | P13-07 | P14-17 |
| RF-11 | reference/staticfiles.md | reference/staticfiles.md | — | godoc `staticfiles`; compat §4.15 | — | P13-07 | P14-17 |
| RF-12 | reference/templating.md | reference/templating.md | — | godoc `templating` | — | P13-07 | P14-17 |
| RF-13 | reference/fastapitest.md | reference/testclient.md | — | api.md §2.4; godoc `fastapitest` | — | P13-07 | P14-17 |
| RF-14 | reference/settings.md | — | — | godoc `settings`; compat §4.18 | — | P13-07 | P14-17 |
| RF-15 | reference/uvicorn.md | — | — | api.md §2.5; reference/uvicorn.md（調査ノート）; godoc `uvicorn` | — | P13-07 | P14-17 |
| RF-16 | reference/graphql.md | — | — | graphql.md; godoc `graphql` | — | P13-07、P10-10 | P14-17 |
| RF-17 | reference/grpcx.md | — | — | grpc.md; godoc `grpcx` | — | P13-07、P11-09 | P14-17 |
| RF-18 | reference/telemetry.md | — | — | godoc `telemetry`; P12-01 の成果 | — | P13-07、P12-01 | P14-17 |
<!-- docscheck:pages:end -->

FastAPI の `reference/` の他のページ（`status.md`・`uploadfile.md`・`dependencies.md`・`apirouter.md`・`background.md`・`request.md`・`websockets.md`・`httpconnection.md`・`response.md`・`responses.md`・`sse.md`・`encoders.md`）は `reference/fastapi.md` の節と `reference/fastapi-names.md` の行で扱い、ページを分けない（Go では 1 つのルートパッケージにまとまっているため）。

### A.8 移行・互換性

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| MG-01 | migration/index.md | — | — | architecture.md §1（非目標）、§6; compat §4.3 | — | P13-04 | P14-18 |
| MG-02 | migration/concepts.md | — | — | architecture.md §6、§7; api.md §3〜§7 | —（ページ全体が考え方の違い: 型とタグ、DI、`error`、非同期） | P13-04 | P14-18 |
| MG-03 | migration/porting-an-app.md | — | examples/bigger-applications | api.md §3、付録 A.6; compat §4.16 | — | P13-04 | P14-18 |
| MG-04 | migration/pitfalls.md | — | — | compat §4（利用者に見える差を選ぶ）、§3.1 の備考 | — | P13-04 | P14-18 |
| CP-01 | compatibility/index.md | — | — | CLAUDE.md §10; compat §1、§2; 本書 §4.5（状態の表） | — | P13-04 | P14-18 |
| CP-02 | compatibility/matrix.md | — | — | compat §3（`{* @matrix *}` で生成） | — | P13-04 | P14-18 |
| CP-03 | compatibility/differences.md | — | — | compat §4（領域ごとに英語で要約。節ごとに id） | — | P13-04 | P14-18 |
<!-- docscheck:pages:end -->

### A.9 About

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| AB-01 | about/index.md | about/index.md | — | — | — | — | P14-18 |
| AB-02 | about/alternatives.md | alternatives.md | — | architecture.md §1; CLAUDE.md §2（参照実装） | — | — | P14-18 |
| AB-03 | about/history-design-future.md | history-design-future.md | — | architecture.md §1; CLAUDE.md §3; PLAN.md（リンクだけ） | — | — | P14-18 |
| AB-04 | about/benchmarks.md | benchmarks.md | — | `docs/benchmarks.md`（区間の取り込み。§4.5。比較は FastAPI + uvicorn と同じシナリオ） | — | P13-01 | P14-18 |
| AB-05 | about/faq.md | — | — | compat §4.3; 本書 §1.4 | — | — | P14-18 |
| AB-06 | about/help.md | help-fastapi.md | — | P14-25（Issue・Discussions・private vulnerability reporting）; D-075 | — | P14-25 | P14-18 |
| AB-07 | about/glossary.md | — | — | 本書 §6.5 | — | — | P14-03 |
| AB-08 | about/license.md | — | — | `LICENSE`、`NOTICE`; 本書 §3.7 | — | — | P14-18 |
| AB-09 | release-notes.md | release-notes.md | — | `CHANGELOG.md`（区間の取り込み。§4.5） | — | P14-25 | P14-18 |
<!-- docscheck:pages:end -->

### A.10 コントリビューター（P14-19 で詳細化。`Facts`・`Depends` は `contributing-docs.md` §3.5）

<!-- docscheck:pages:begin -->
| ID | Path | FastAPI | Examples | Facts | Differences | Depends | Task |
|---|---|---|---|---|---|---|---|
| CT-01 | contributing/index.md | contributing.md | — | contributing-docs.md §4.1; CLAUDE.md §13〜§15（要約）; `CONTRIBUTING.md`・`CODE_OF_CONDUCT.md`・`SECURITY.md`（P14-25）; PLAN.md・docs/plan/decisions.md（リンクだけ）; `LICENSE` | — | P14-19、P14-25 | P14-20 |
| CT-02 | contributing/setup.md | — | — | contributing-docs.md §4.2; CLAUDE.md §2、§11、§12; `Makefile`; `go.mod`; `.github/workflows/ci.yml`・`docs.yml`; `.golangci.yml`; `site/.python-version`・`compat/python/.python-version`; docs/release.md §3 | — | P14-19、P0-04 | P14-20 |
| CT-03 | contributing/repository-layout.md | — | — | contributing-docs.md §4.3; layout.md §0、§2.4、§3.2〜§3.6; architecture.md §4.2; `.golangci.yml`（depguard） | — | P14-19 | P14-20 |
| CT-04 | contributing/workflow.md | — | — | contributing-docs.md §4.4、§9.9、§9.10; CLAUDE.md §11、§12; `.github/workflows/*.yml`; `.github/PULL_REQUEST_TEMPLATE.md`（P14-25） | — | P14-19、P14-25、P0-04 | P14-20 |
| CT-05 | contributing/dependency-policy.md | — | — | contributing-docs.md §4.5; CLAUDE.md §12（依存ポリシー）; `.golangci.yml`（depguard）; `go.mod`; `cmd/fastapi-go-vet/go.mod`; `examples/*/go.mod`; D-079、D-092、D-093、D-095、D-102 | — | P14-19 | P14-20 |
| CT-06 | contributing/coding-style.md | — | — | contributing-docs.md §4.6; CLAUDE.md §3、§12; api.md §14; layout.md §4.3 | — | P14-19 | P14-20 |
| CT-07 | contributing/architecture/index.md | — | — | contributing-docs.md §5.1; CLAUDE.md §3; architecture.md §1、§4.1、§6 | — | P14-19 | P14-21 |
| CT-08 | contributing/architecture/request-flow.md | — | — | contributing-docs.md §5.2; architecture.md §4.3; api.md §6、§7、§9.4 | — | P14-19 | P14-21 |
| CT-09 | contributing/architecture/build.md | — | — | contributing-docs.md §5.3; CLAUDE.md §3 の 3・7; api.md §3、§5.2.1、§8.3; architecture.md §7 の 9 | — | P14-19 | P14-21 |
| CT-10 | contributing/architecture/dependency-injection.md | — | — | contributing-docs.md §5.4; api.md §5〜§5.4; architecture.md §7 の 2〜4; D-076 | — | P14-19 | P14-21 |
| CT-11 | contributing/architecture/schema-and-validation.md | — | — | contributing-docs.md §5.5; api.md §2.2、§4、§15.2; reference/pydantic.md（リンク）; schema-naming.md; union.md; D-112 | — | P14-19 | P14-21 |
| CT-12 | contributing/architecture/openapi.md | — | — | contributing-docs.md §5.6; api.md §8.3、§8.4; CLAUDE.md §10; compat §4.13; D-067 | — | P14-19、P4-07 | P14-21 |
| CT-13 | contributing/architecture/concurrency.md | — | — | contributing-docs.md §5.7; architecture.md §7; CLAUDE.md §7; api.md §5.2.6; D-107、D-108、D-112 | — | P14-19 | P14-21 |
| CT-14 | contributing/testing/index.md | — | — | contributing-docs.md §6.1; CLAUDE.md §10、§11、§12（テスト）; orchestration.md §15.5（階層の名前は出さない）; `Makefile`; `.github/workflows/ci.yml`; docs/conformance.md | — | P14-19 | P14-22 |
| CT-15 | contributing/testing/compat.md | — | — | contributing-docs.md §6.2; CLAUDE.md §10; compat §1、§2、§4.46; `compat/doc.go`・`compat/golden/doc.go`・`entry.go`・`case.go`（`scenario.json` の書式と印）・`compat/python/gen.py`・`check_ref_tests.py`; Makefile（`compat`・`compat-ref`）; `ci.yml`（compat ジョブ） | — | P14-19、P13-01 | P14-22 |
| CT-16 | contributing/testing/fuzz-race-synctest.md | — | — | contributing-docs.md §6.3; CLAUDE.md §12; `scripts/fuzz-short`; `ci.yml`（fuzz ジョブ）; `internal/racecheck`; D-113 | — | P14-19、P13-03 | P14-22 |
| CT-17 | contributing/testing/benchmarks.md | — | — | contributing-docs.md §6.4; docs/benchmarks.md §2、§5、§6、§10; Makefile（`bench`・`bench-quick`・`bench-median`・`bench-compare`）; `tools/bench/README.md`; D-110 | — | P14-19、P13-01 | P14-22 |
| CT-18 | contributing/adding/index.md | — | — | contributing-docs.md §7.1 | — | P14-19 | P14-23 |
| CT-19 | contributing/adding/public-api.md | — | — | contributing-docs.md §7.2; layout.md §2.4、§3.5、§3.6; api.md §14、§15; CLAUDE.md §14; Makefile（`generate`・`facade-check`・`docs-ref`）; D-061、D-114 | — | P14-19、P13-07 | P14-23 |
| CT-20 | contributing/adding/middleware.md | — | — | contributing-docs.md §7.3; api.md §9; godoc `middleware`; architecture.md §4.3 | — | P14-19 | P14-23 |
| CT-21 | contributing/adding/security-scheme.md | — | — | contributing-docs.md §7.4; api.md §2.3、§5.4; CLAUDE.md §10; D-065 | — | P14-19 | P14-23 |
| CT-22 | contributing/adding/schema-type.md | — | — | contributing-docs.md §7.5; api.md §2.2; reference/pydantic.md §0.3（リンク）; schema-naming.md | — | P14-19 | P14-23 |
| CT-23 | contributing/adding/struct-tag.md | — | — | contributing-docs.md §7.6; api.md §4; compat §4.8; vet.md; D-093 | — | P14-19 | P14-23 |
| CT-24 | contributing/adding/decisions.md | — | — | contributing-docs.md §7.7、§2.5; CLAUDE.md §10、§13、§14; docs/plan/decisions.md（リンク） | — | P14-19 | P14-23 |
| CT-25 | contributing/writing-docs.md | — | — | 本書 §4〜§6; contributing-docs.md §7.8; D-114 | — | P14-01（追記は P14-23、P14-34） | P14-03 |
| CT-26 | contributing/translations.md | translations.md | — | 本書 §2 | — | P14-28 | P14-29 |
| CT-27 | contributing/release.md | — | — | contributing-docs.md §7.9; docs/release.md; api.md §15; `CHANGELOG.md`; 本書 §3.6 | — | P14-19、P14-25 | P14-23 |
| CT-28 | contributing/ai-development.md | ai-development.md | — | contributing-docs.md §8; CLAUDE.md §11、§13、§15、§16; orchestration.md §15.2、§15.3、§15.5; harness/design.md §16.1、§16.3、§16.7、§16.9; `.claude/agents/*.md`、`.claude/settings.json` | — | P14-19 | P14-24 |
<!-- docscheck:pages:end -->

### A.11 網羅の確認

- マトリクス: tutorial 51（A.2）、advanced 36（A.3）、how-to 12（A.6）、計 99 行。compat.md §3 の全行と ID・パスが一致する（本書の作成時に機械的に照合した。以後は C05・C06 が検査する）。
- Go 固有の章: はじめに・Go の基礎 8（A.1）、GraphQL 9・gRPC 7・CLI とツール 6（A.4）、デプロイ 12（A.5）、リファレンス 18（A.7）、移行・互換性 7（A.8）、About 9（A.9）、コントリビューター 28（A.10）。
- 合計 203 ページ。
- 付録 A が挙げる example は 95 ディレクトリ。2026-12-23 の時点で未作成のもの（`Depends` のタスクが作る）: `quickstart`・`learn-go-types`・`learn-concurrency`（P14-31）、`schema-extra-example`・`additional-responses`・`openapi-callbacks`・`openapi-webhooks`・`path-operation-advanced-configuration`・`advanced-types`・`testing-database`（P14-32）、`server-sent-events`・`stream-data`・`strict-content-type`（P5-09）、`security-oauth2-scopes`・`authentication-error-status-code`（P6-06）、`static-files`・`templates`・`using-request-directly`・`wsgi`・`custom-request-and-route`・`frontend`・`settings`（P7-12）、`websockets`・`testing-websockets`（P9-05・P9-06）、`opentelemetry`（P12-01）、`testing`・`debugging`・`async-tests`（P12-05）、`sql-databases`（P12-06）、`generate-clients`（P4-08）、`separate-openapi-schemas`（P4-06）、`graphql`（P10-10）、`unified`（P11-09）。作業中のタスク（P3-10、P5-09）が作成済みのもの（`dependencies-*`、`advanced-dependencies`、`additional-status-codes` など）は数えていない。
- 既存の example はすべて付録 A のどこかに載る（`examples/_compat` は golden の置き場で example ではない。C07 の対象外）。
