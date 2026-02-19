# basa

Biblioteca Go para conectar e consumir o servidor `databasa` via gRPC.
Ela e independente do repositorio do servidor (`databasa`) e pode conectar em qualquer instancia rodando em VPS/local.

## Instalacao

```bash
go get github.com/futlize/basa
```

## Geracao do protobuf

Para atualizar `pb/databasa.pb.go` e `pb/databasa_grpc.pb.go` a partir de `proto/databasa.proto`:

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
go generate ./...
```

Observacao: o binario `protoc` tambem precisa estar instalado no sistema.

## Metodos suportados

A lib suporta todos os metodos do `databasa`:

- alto nivel: `Login`, `CreateCollection`, `DeleteCollection`, `ListCollections`, `CreateIndex`, `DropIndex`, `Insert`, `BatchInsert`, `Get`, `Delete`, `Search`
- RPC completo (request/response do proto): `LoginRPC`, `CreateCollectionRPC`, `DeleteCollectionRPC`, `ListCollectionsRPC`, `CreateIndexRPC`, `DropIndexRPC`, `InsertRPC`, `BatchInsertRPC`, `GetRPC`, `DeleteRPC`, `SearchRPC`

## Autenticacao

O `databasa` usa sessao por conexao gRPC. No `basa` voce pode:

- informar `APIKey` em `basa.Config` para fazer `Login` automaticamente no `Connect`
- ou chamar `client.Login(...)` manualmente apos conectar

## Exemplo completo

```go
package main

import (
	"context"
	"log"
	"time"

	"github.com/futlize/basa"
	pb "github.com/futlize/basa/pb"
)

func main() {
	ctx := context.Background()

	client, err := basa.Connect(ctx, basa.Config{
		Address:     "localhost:50051",
		CallTimeout: 5 * time.Second,
		APIKey:      "dbs1.<key_id>.<secret>",
	})
	if err != nil {
		log.Fatal(err)
	}
	defer client.Close()

	collection := "docs_complete"

	// 1) Collection
	if err := client.CreateCollection(ctx, collection, 3, basa.MetricCosine); err != nil {
		log.Fatal(err)
	}

	collections, err := client.ListCollections(ctx)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("collections: %d", len(collections))

	// 2) Index
	if err := client.CreateIndex(ctx, collection, 16, 200); err != nil {
		log.Fatal(err)
	}

	// 3) Insert e BatchInsert
	if err := client.Insert(ctx, collection, "doc:1", []float32{0.1, 0.2, 0.3}); err != nil {
		log.Fatal(err)
	}

	inserted, err := client.BatchInsert(ctx, collection, []basa.BatchItem{
		{Key: "doc:2", Embedding: []float32{0.2, 0.3, 0.4}},
		{Key: "doc:3", Embedding: []float32{0.3, 0.4, 0.5}},
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("batch inserted: %d", inserted)

	// 4) Get
	got, err := client.Get(ctx, collection, "doc:1")
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("get key=%s dim=%d", got.Key, len(got.Embedding))

	// 5) Search (alto nivel)
	results, err := client.Search(
		ctx,
		collection,
		[]float32{0.1, 0.2, 0.31},
		5,
		basa.SearchOptions{EfSearch: 50, IncludeEmbedding: false},
	)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("search results: %d", len(results))

	// 6) Search RPC completo (request/response proto)
	searchResp, err := client.SearchRPC(ctx, &pb.SearchRequest{
		Collection:       collection,
		Embedding:        []float32{0.1, 0.2, 0.31},
		TopK:             3,
		EfSearch:         50,
		IncludeEmbedding: true,
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("search rpc results: %d", len(searchResp.Results))

	// 7) Delete de item
	if err := client.Delete(ctx, collection, "doc:1"); err != nil {
		log.Fatal(err)
	}

	// 8) DropIndex + DeleteCollection (cleanup)
	if err := client.DropIndex(ctx, collection); err != nil {
		log.Fatal(err)
	}
	if err := client.DeleteCollection(ctx, collection); err != nil {
		log.Fatal(err)
	}
}
```

## Recursos

- conexao gRPC com ou sem TLS
- login por conexao (manual ou automatico via `Config.APIKey`)
- timeout padrao para dial e chamadas
- metodos de alto nivel para fluxo comum
- metodos RPC completos para request/response do proto
- acesso ao cliente gRPC bruto via `Raw()`
- contrato proto versionado localmente em `proto/databasa.proto`
