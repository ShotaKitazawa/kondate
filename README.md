# kondate

献立メモ PWA。日々の昼食・夕食の献立と買い物リストを管理する。

## 構成

| レイヤー | 技術 |
|----------|------|
| フロントエンド | React + TypeScript + Vite (PWA) |
| バックエンド | Go、SQLite |
| ミラー | Go (sidecar)、Google Sheets API |
| 認証 | OIDC (JWT Bearer) |
| デプロイ | Kubernetes、単一コンテナ（フロントエンドを埋め込み） |

## ローカル開発

### 前提

[mise](https://mise.jdx.dev/) をインストール済みであること。

```sh
mise install
```

### 起動

```sh
# バックエンド + フロントエンドを同時起動（ホットリロード付き）
mise run dev
```

- バックエンド: http://localhost:8080 (`--disable-oidc` フラグで認証スキップ)
- フロントエンド: http://localhost:5173

### Docker Compose で起動する場合

```sh
# .env を作成して OIDC 設定を記載
cat > .env <<'EOF'
OIDC_ISSUER=https://example.auth0.com/
OIDC_AUDIENCE=https://api.example.com
OIDC_CLIENT_ID=your-client-id
EOF
docker compose up
```

## 主なタスク

```sh
mise run generate   # コード生成（API・DB）
mise run format     # フォーマット
mise run ci         # ビルド・lint・テスト（全部）
mise run pre-merge  # マージ前チェック（generate → format → ci）
```

## 環境変数（バックエンド）

| 変数 | 説明 |
|------|------|
| `DB_PATH` | SQLite ファイルパス（例: `/data/app.db`） |
| `OIDC_ISSUER` | OIDC issuer URL |
| `OIDC_AUDIENCE` | OIDC audience |
| `OIDC_CLIENT_ID` | OIDC client ID（フロントエンドへ `/api/oidc-config` 経由で公開される） |

## Google Spreadsheet ミラー

sidecar (`sidecar/`) が SQLite の内容をスプレッドシートへ一方向に書き出す。kondate の停止中の閲覧や、AI による readonly の分析に使う。`blocks` / `day_entries` / `shopping_items` / `_meta` の各シートは上書きされるため、手で編集しない。

### セットアップ

1. Google Cloud で Sheets API を有効にし、サービスアカウントと JSON 鍵を作成する
2. スプレッドシートを作成し、サービスアカウントのメールアドレスに編集権限を付けて共有する
3. 鍵とスプレッドシート ID を Secret `kondate-sheets-sync` (キー: `credentials.json`, `spreadsheet_id`) として登録する

| 変数 | 説明 |
|------|------|
| `DB_PATH` | SQLite ファイルパス (デフォルト: `/data/app.db`) |
| `SPREADSHEET_ID` | 書き出し先のスプレッドシート ID |
| `GOOGLE_APPLICATION_CREDENTIALS` | サービスアカウントの JSON 鍵のパス |
| `SYNC_INTERVAL` | 同期間隔 (デフォルト: `30s`) |

### 復元

ボリュームを失うと、sidecar はシートの上書きを拒否してエラーを出し続ける。次のコマンドでシートから DB を作り直す。

```sh
kubectl exec deploy/kondate -c sheets-sync -- /sheets-sync restore
```

献立や買い物リストが既に登録されている場合は `--force` が必要 (登録済みの内容は消える)。

シートを捨てて現在の DB を正とする場合は、`blocks` / `day_entries` / `shopping_items` の中身を消去する。

## デプロイ

```sh
# コンテナイメージのビルド
docker build -t ghcr.io/ShotaKitazawa/kondate:latest .

# Kubernetes へ適用
kubectl apply -k manifests/
```
