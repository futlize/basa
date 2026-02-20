# basa

Cliente Go oficial para o `databasa` via gRPC.

A lib oferece duas camadas:
- `*RPC`: acesso direto aos métodos protobuf (controle total da request/response).
- conveniência: métodos mais simples para uso comum (`CreateCollection`, `Insert`, `Search`, etc).

## Compatibilidade

- Serviço gRPC: `databasa.Databasa`
- Porta padrão do servidor: `localhost:50051`
- Métricas suportadas: `COSINE`, `L2`, `DOT_PRODUCT`
- Auth padrão do servidor: login por API key (`Login`) por conexão/canal

## Instalação

```bash
go get github.com/futlize/basa
```

## Conexão

### 1) Conectar sem TLS (dev/local)

```go
ctx := context.Background()

client, err := basa.Connect(ctx, basa.Config{
    Address:     "localhost:50051",
    UseTLS:      false,
    APIKey:      os.Getenv("DATABASA_API_KEY"), // opcional; se setado, faz Login no Connect
    CallTimeout: 10 * time.Second,
})
if err != nil {
    log.Fatal(err)
}
defer client.Close()
```

### 2) Conectar com TLS

```go
caPEM, err := os.ReadFile("certs/server.crt")
if err != nil {
    log.Fatal(err)
}

roots := x509.NewCertPool()
if !roots.AppendCertsFromPEM(caPEM) {
    log.Fatal("falha ao carregar CA")
}

client, err := basa.Connect(context.Background(), basa.Config{
    Address: "db.example.com:50051",
    UseTLS:  true,
    TLSConfig: &tls.Config{
        RootCAs: roots,
    },
    APIKey: os.Getenv("DATABASA_API_KEY"),
})
if err != nil {
    log.Fatal(err)
}
defer client.Close()
```

## Como autenticação funciona

- `Connect(..., Config{APIKey: "..."})`: conecta e já executa `Login`.
- Se `APIKey` estiver vazio, você chama `client.Login(...)` manualmente.
- A sessão de auth é por conexão gRPC. Se abrir novo canal/reconectar, precisa de novo `Login`.

## Config (`basa.Config`)

- `Address string`: endpoint `host:port`. Vazio usa `basa.DefaultAddress`.
- `UseTLS bool`: habilita TLS (`true`) ou inseguro (`false`).
- `TLSConfig *tls.Config`: config TLS customizada quando `UseTLS=true`.
- `DialTimeout time.Duration`: timeout de conexão quando o contexto não tem deadline.
- `CallTimeout time.Duration`: timeout padrão por RPC quando o contexto não tem deadline.
- `APIKey string`: se preenchido, `Connect` chama `Login` automaticamente.
- `DialOptions []grpc.DialOption`: opções extras do dial.
- `CallOptions []grpc.CallOption`: opções extras aplicadas em todas as RPCs.

## Tipos auxiliares

- `basa.Metric`: alias de `pb.Metric`.
- Constantes:
  - `basa.MetricCosine`
  - `basa.MetricL2`
  - `basa.MetricDotProduct`
- `basa.BatchItem`:
  - `Key string`
  - `Embedding []float32`
- `basa.WriteOptions`:
  - `CreatedAtUnixMilli *int64`: envia metadata `x-databasa-created-at-unix-ms` em `Insert`/`BatchInsert`.
- `basa.SearchOptions`:
  - `EfSearch uint32`
  - `IncludeEmbedding bool`
  - `MinSimilarity *float32`: envia metadata `x-min-similarity` no `Search`.

## Referência completa de métodos

### Conexão e utilitários

### `Connect(ctx, cfg) (*Client, error)`

- O que faz: abre conexão gRPC bloqueante (`WithBlock`) e cria `Client`.
- Como funciona:
  - usa `DefaultAddress` se `cfg.Address` vier vazio.
  - aplica timeout de dial se o `ctx` não tiver deadline.
  - se `cfg.APIKey` estiver preenchida, chama `Login` no fim da conexão.
- Retorna:
  - `*Client` pronto para uso.
  - `error` em falha de dial/login.

### `(*Client).Close() error`

- O que faz: fecha a conexão gRPC.
- Retorna: erro de fechamento (ou `nil`).

### `(*Client).Raw() pb.DatabasaClient`

- O que faz: expõe client protobuf bruto.
- Retorna: `pb.DatabasaClient` (ou `nil` se client for `nil`).

### `(*Client).Conn() *grpc.ClientConn`

- O que faz: expõe a conexão gRPC subjacente.
- Retorna: `*grpc.ClientConn` (ou `nil` se client for `nil`).

### Métodos RPC diretos (`*RPC`)

Observações gerais:
- Todos aceitam `opts ...grpc.CallOption`.
- Todos aplicam `CallTimeout` (se configurado) quando `ctx` não tem deadline.
- Quando `req` é `nil`, a lib cria request vazia para evitar panic.

### `LoginRPC(ctx, req) (*emptypb.Empty, error)`

- Executa `Databasa.Login`.
- `req.Value` deve conter a API key (`dbs1.<id>.<secret>`).
- Retorna `*emptypb.Empty` + `error`.

### `CreateCollectionRPC(ctx, req) (*pb.CreateCollectionResponse, error)`

- Cria coleção vetorial.
- Request: `Name`, `Dimension`, `Metric`.
- Retorna response vazia (`CreateCollectionResponse`) + `error`.

### `DeleteCollectionRPC(ctx, req) (*pb.DeleteCollectionResponse, error)`

- Remove coleção.
- Request: `Name`.
- Retorna response vazia + `error`.

### `ListCollectionsRPC(ctx, req) (*pb.ListCollectionsResponse, error)`

- Lista metadados de todas as coleções.
- Retorna `Collections []*pb.CollectionInfo` + `error`.

### `CreateIndexRPC(ctx, req) (*pb.CreateIndexResponse, error)`

- Cria índice HNSW da coleção.
- Request: `Collection`, `M`, `EfConstruction`.
- Retorna response vazia + `error`.

### `DropIndexRPC(ctx, req) (*pb.DropIndexResponse, error)`

- Remove índice da coleção.
- Request: `Collection`.
- Retorna response vazia + `error`.

### `InsertRPC(ctx, req) (*pb.InsertResponse, error)`

- Upsert de 1 vetor por `Key`.
- Request: `Collection`, `Key`, `Embedding`.
- Retorna response vazia + `error`.

### `GetRPC(ctx, req) (*pb.GetResponse, error)`

- Busca vetor por `Key`.
- Request: `Collection`, `Key`.
- Retorno:
  - `Key string`
  - `Embedding []float32`
  - `CreatedAtUnixMs int64`

### `DeleteRPC(ctx, req) (*pb.DeleteResponse, error)`

- Remove vetor por `Key`.
- Request: `Collection`, `Key`.
- Retorna response vazia + `error`.

### `BatchInsertRPC(ctx, req) (*pb.BatchInsertResponse, error)`

- Upsert em lote.
- Request: `Collection`, `Items`.
- Retorno:
  - `Inserted uint64`: quantidade inserida/atualizada com sucesso.

### `SearchRPC(ctx, req) (*pb.SearchResponse, error)`

- Busca vetorial (`top_k`).
- Request: `Collection`, `Embedding`, `TopK`, `EfSearch`, `IncludeEmbedding`.
- Retorno:
  - `Results []*pb.SearchResult`
  - Cada `SearchResult` contém `Key`, `Score` e opcional `Embedding`.

### Métodos de conveniência

### `Login(ctx, apiKey) error`

- Atalho para `LoginRPC`.
- Valida `apiKey` não vazia.
- Retorna apenas `error`.

### `CreateCollection(ctx, name, dimension, metric) error`

- Atalho para `CreateCollectionRPC`.
- Retorna apenas `error`.

### `DeleteCollection(ctx, name) error`

- Atalho para `DeleteCollectionRPC`.
- Retorna apenas `error`.

### `ListCollections(ctx) ([]*pb.CollectionInfo, error)`

- Atalho para `ListCollectionsRPC`.
- Retorna lista de coleções + `error`.

### `CreateIndex(ctx, collection, m, efConstruction) error`

- Atalho para `CreateIndexRPC`.
- Retorna apenas `error`.

### `DropIndex(ctx, collection) error`

- Atalho para `DropIndexRPC`.
- Retorna apenas `error`.

### `Insert(ctx, collection, key, embedding) error`

- Upsert simples sem metadata adicional.
- Retorna apenas `error`.

### `InsertWithOptions(ctx, collection, key, embedding, writeOpts) error`

- Igual ao `Insert`, mas com `WriteOptions`.
- Se `writeOpts.CreatedAtUnixMilli != nil`, envia metadata de timestamp customizado.
- Retorna apenas `error`.

### `BatchInsert(ctx, collection, items) (uint64, error)`

- Upsert em lote sem metadata adicional.
- Retorna `inserted` e `error`.

### `BatchInsertWithOptions(ctx, collection, items, writeOpts) (uint64, error)`

- Igual ao `BatchInsert`, mas com `WriteOptions`.
- Retorna `inserted` e `error`.

### `Get(ctx, collection, key) (*pb.GetResponse, error)`

- Atalho para `GetRPC`.
- Retorna `GetResponse` completo + `error`.

### `Delete(ctx, collection, key) error`

- Atalho para `DeleteRPC`.
- Retorna apenas `error`.

### `Search(ctx, collection, embedding, topK, searchOpts) ([]*pb.SearchResult, error)`

- Busca vetorial com opções.
- `searchOpts.EfSearch`: ajusta beam width de busca.
- `searchOpts.IncludeEmbedding`: inclui embeddings no retorno.
- `searchOpts.MinSimilarity`: envia filtro mínimo por metadata (`x-min-similarity`).
- Retorna lista ordenada de `SearchResult` + `error`.

## Exemplo completo de uso

```go
package main

import (
    "context"
    "log"
    "os"
    "time"

    "github.com/futlize/basa"
)

func main() {
    apiKey := os.Getenv("DATABASA_API_KEY")

    client, err := basa.Connect(context.Background(), basa.Config{
        Address:     "localhost:50051",
        UseTLS:      false,
        APIKey:      apiKey,
        CallTimeout: 5 * time.Second,
    })
    if err != nil {
        log.Fatal(err)
    }
    defer client.Close()

    ctx := context.Background()

    if err := client.CreateCollection(ctx, "docs", 3, basa.MetricCosine); err != nil {
        log.Fatal(err)
    }

    if err := client.Insert(ctx, "docs", "doc:1", []float32{0.1, 0.2, 0.3}); err != nil {
        log.Fatal(err)
    }

    createdAt := time.Now().Add(-time.Minute).UnixMilli()
    if err := client.InsertWithOptions(
        ctx,
        "docs",
        "doc:2",
        []float32{0.2, 0.1, 0.3},
        basa.WriteOptions{CreatedAtUnixMilli: &createdAt},
    ); err != nil {
        log.Fatal(err)
    }

    got, err := client.Get(ctx, "docs", "doc:1")
    if err != nil {
        log.Fatal(err)
    }
    log.Printf("key=%s created_at=%d", got.Key, got.CreatedAtUnixMs)

    minSim := float32(0.70)
    results, err := client.Search(ctx, "docs", []float32{0.1, 0.2, 0.3}, 5, basa.SearchOptions{
        EfSearch:         64,
        IncludeEmbedding: true,
        MinSimilarity:    &minSim,
    })
    if err != nil {
        log.Fatal(err)
    }

    for _, r := range results {
        log.Printf("hit key=%s score=%f", r.Key, r.Score)
    }
}
```

## Códigos de erro gRPC comuns

- `UNAUTHENTICATED`: canal sem `Login` válido.
- `PERMISSION_DENIED`: usuário sem role necessária.
- `INVALID_ARGUMENT`: request inválida (dimensão, top_k, batch, etc).
- `NOT_FOUND`: coleção/chave não encontrada.
- `ALREADY_EXISTS`: coleção/índice já existe.
- `RESOURCE_EXHAUSTED`: limite de guardrail/capacidade atingido.
- `DEADLINE_EXCEEDED`: timeout de contexto/RPC.

## Dicas de produção

- Use uma conexão longa e reutilize o mesmo `Client`.
- Configure `CallTimeout` e deadlines explícitos em operações críticas.
- Em TLS, prefira CA válida em `RootCAs`; evite `InsecureSkipVerify`.
- Para máxima flexibilidade, use `*RPC` com requests protobuf completas.

