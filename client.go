package basa

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	pb "github.com/futlize/basa/pb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	emptypb "google.golang.org/protobuf/types/known/emptypb"
	wrapperspb "google.golang.org/protobuf/types/known/wrapperspb"
)

const (
	// DefaultAddress is used when Config.Address is empty.
	DefaultAddress = "localhost:50051"

	defaultDialTimeout = 5 * time.Second

	// Metadata keys supported by Databasa server.
	insertCreatedAtUnixMilliHeader = "x-databasa-created-at-unix-ms"
	searchMinSimilarityHeader      = "x-min-similarity"
)

var (
	// ErrNilClient reports method calls on an uninitialized client.
	ErrNilClient = errors.New("basa: client is nil")
	// ErrEmptyAPIKey reports login attempts with an empty API key.
	ErrEmptyAPIKey = errors.New("basa: api key is empty")
)

// Metric aliases pb.Metric so callers can use this package without importing pb.
type Metric = pb.Metric

const (
	// Supported distance/similarity metrics.
	MetricCosine     = pb.Metric_COSINE
	MetricL2         = pb.Metric_L2
	MetricDotProduct = pb.Metric_DOT_PRODUCT
)

// Config controls connection setup and default call behavior.
type Config struct {
	// Address is the Databasa gRPC endpoint in host:port format.
	// Empty value defaults to DefaultAddress.
	Address string

	// UseTLS enables TLS transport. When false, insecure transport is used.
	UseTLS bool

	// TLSConfig customizes TLS when UseTLS is true.
	// Nil value uses an empty tls.Config.
	TLSConfig *tls.Config

	// DialTimeout is applied only when Connect receives a context without deadline.
	// Non-positive values fall back to the internal default.
	DialTimeout time.Duration

	// CallTimeout is applied to each RPC when its context has no deadline.
	// Zero disables automatic per-call deadlines.
	CallTimeout time.Duration

	// APIKey performs a Login handshake automatically during Connect when non-empty.
	// Leave empty to manage Login manually.
	APIKey string

	// DialOptions are appended after transport credentials and WithBlock.
	DialOptions []grpc.DialOption

	// CallOptions are appended to every RPC invocation.
	CallOptions []grpc.CallOption
}

// BatchItem represents one upsert entry for BatchInsert.
type BatchItem struct {
	// Key uniquely identifies the vector in the collection.
	Key string
	// Embedding must match the collection dimension.
	Embedding []float32
}

// SearchOptions controls optional Search parameters.
type SearchOptions struct {
	// EfSearch tunes HNSW search breadth (0 keeps server default).
	EfSearch uint32
	// IncludeEmbedding requests result vectors in the response payload.
	IncludeEmbedding bool
	// MinSimilarity applies a minimum similarity filter using Databasa metadata.
	// This is supported by COSINE and DOT_PRODUCT collections.
	MinSimilarity *float32
}

// WriteOptions controls optional metadata for write operations.
type WriteOptions struct {
	// CreatedAtUnixMilli overrides created_at timestamp in Unix milliseconds.
	// Nil keeps server timestamp behavior.
	CreatedAtUnixMilli *int64
}

// Client wraps a Databasa gRPC connection and default call options.
type Client struct {
	conn *grpc.ClientConn
	rpc  pb.DatabasaClient

	callTimeout time.Duration
	callOptions []grpc.CallOption
}

// Connect establishes a blocking gRPC connection to Databasa and returns a ready client.
//
// Behavior:
// - If cfg.Address is empty, DefaultAddress is used.
// - If ctx has no deadline, cfg.DialTimeout (or default) is applied.
// - The dial is blocking (grpc.WithBlock), so errors are returned during Connect.
// - If cfg.APIKey is non-empty, Login is executed on the connected channel.
func Connect(ctx context.Context, cfg Config) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	address := cfg.Address
	if address == "" {
		address = DefaultAddress
	}

	dialTimeout := cfg.DialTimeout
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}

	dialOpts := make([]grpc.DialOption, 0, len(cfg.DialOptions)+2)
	if cfg.UseTLS {
		tlsCfg := cfg.TLSConfig
		if tlsCfg == nil {
			tlsCfg = &tls.Config{}
		}
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(credentials.NewTLS(tlsCfg)))
	} else {
		dialOpts = append(dialOpts, grpc.WithTransportCredentials(insecure.NewCredentials()))
	}
	dialOpts = append(dialOpts, grpc.WithBlock())
	dialOpts = append(dialOpts, cfg.DialOptions...)

	dialCtx := ctx
	cancel := func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		dialCtx, cancel = context.WithTimeout(ctx, dialTimeout)
	}
	defer cancel()

	conn, err := grpc.DialContext(dialCtx, address, dialOpts...)
	if err != nil {
		return nil, err
	}

	callOpts := append([]grpc.CallOption(nil), cfg.CallOptions...)

	client := &Client{
		conn:        conn,
		rpc:         pb.NewDatabasaClient(conn),
		callTimeout: cfg.CallTimeout,
		callOptions: callOpts,
	}

	if apiKey := strings.TrimSpace(cfg.APIKey); apiKey != "" {
		if err := client.Login(ctx, apiKey); err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("basa: connect login failed: %w", err)
		}
	}

	return client, nil
}

// Close releases the underlying gRPC connection.
// It is safe to call Close multiple times.
func (c *Client) Close() error {
	if c == nil || c.conn == nil {
		return nil
	}
	return c.conn.Close()
}

// Raw exposes the generated protobuf client for direct, low-level RPC usage.
func (c *Client) Raw() pb.DatabasaClient {
	if c == nil {
		return nil
	}
	return c.rpc
}

// Conn returns the underlying gRPC client connection.
// This is useful for advanced integrations (interceptors, connectivity checks).
func (c *Client) Conn() *grpc.ClientConn {
	if c == nil {
		return nil
	}
	return c.conn
}

// LoginRPC executes Databasa.Login.
// Nil req is replaced by an empty request.
func (c *Client) LoginRPC(ctx context.Context, req *wrapperspb.StringValue, opts ...grpc.CallOption) (*emptypb.Empty, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &wrapperspb.StringValue{}
	}
	return c.rpc.Login(callCtx, req, c.mergeCallOptions(opts)...)
}

// CreateCollectionRPC executes Databasa.CreateCollection with protobuf-level control.
// Nil req is replaced by an empty request.
func (c *Client) CreateCollectionRPC(ctx context.Context, req *pb.CreateCollectionRequest, opts ...grpc.CallOption) (*pb.CreateCollectionResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.CreateCollectionRequest{}
	}
	return c.rpc.CreateCollection(callCtx, req, c.mergeCallOptions(opts)...)
}

// DeleteCollectionRPC executes Databasa.DeleteCollection.
// Nil req is replaced by an empty request.
func (c *Client) DeleteCollectionRPC(ctx context.Context, req *pb.DeleteCollectionRequest, opts ...grpc.CallOption) (*pb.DeleteCollectionResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.DeleteCollectionRequest{}
	}
	return c.rpc.DeleteCollection(callCtx, req, c.mergeCallOptions(opts)...)
}

// ListCollectionsRPC executes Databasa.ListCollections.
// Nil req is replaced by an empty request.
func (c *Client) ListCollectionsRPC(ctx context.Context, req *pb.ListCollectionsRequest, opts ...grpc.CallOption) (*pb.ListCollectionsResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.ListCollectionsRequest{}
	}
	return c.rpc.ListCollections(callCtx, req, c.mergeCallOptions(opts)...)
}

// CreateIndexRPC executes Databasa.CreateIndex.
// Nil req is replaced by an empty request.
func (c *Client) CreateIndexRPC(ctx context.Context, req *pb.CreateIndexRequest, opts ...grpc.CallOption) (*pb.CreateIndexResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.CreateIndexRequest{}
	}
	return c.rpc.CreateIndex(callCtx, req, c.mergeCallOptions(opts)...)
}

// DropIndexRPC executes Databasa.DropIndex.
// Nil req is replaced by an empty request.
func (c *Client) DropIndexRPC(ctx context.Context, req *pb.DropIndexRequest, opts ...grpc.CallOption) (*pb.DropIndexResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.DropIndexRequest{}
	}
	return c.rpc.DropIndex(callCtx, req, c.mergeCallOptions(opts)...)
}

// InsertRPC executes Databasa.Insert.
// Nil req is replaced by an empty request.
func (c *Client) InsertRPC(ctx context.Context, req *pb.InsertRequest, opts ...grpc.CallOption) (*pb.InsertResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.InsertRequest{}
	}
	return c.rpc.Insert(callCtx, req, c.mergeCallOptions(opts)...)
}

// GetRPC executes Databasa.Get.
// Nil req is replaced by an empty request.
func (c *Client) GetRPC(ctx context.Context, req *pb.GetRequest, opts ...grpc.CallOption) (*pb.GetResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.GetRequest{}
	}
	return c.rpc.Get(callCtx, req, c.mergeCallOptions(opts)...)
}

// DeleteRPC executes Databasa.Delete.
// Nil req is replaced by an empty request.
func (c *Client) DeleteRPC(ctx context.Context, req *pb.DeleteRequest, opts ...grpc.CallOption) (*pb.DeleteResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.DeleteRequest{}
	}
	return c.rpc.Delete(callCtx, req, c.mergeCallOptions(opts)...)
}

// BatchInsertRPC executes Databasa.BatchInsert.
// Nil req is replaced by an empty request.
func (c *Client) BatchInsertRPC(ctx context.Context, req *pb.BatchInsertRequest, opts ...grpc.CallOption) (*pb.BatchInsertResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.BatchInsertRequest{}
	}
	return c.rpc.BatchInsert(callCtx, req, c.mergeCallOptions(opts)...)
}

// SearchRPC executes Databasa.Search.
// Nil req is replaced by an empty request.
func (c *Client) SearchRPC(ctx context.Context, req *pb.SearchRequest, opts ...grpc.CallOption) (*pb.SearchResponse, error) {
	callCtx, cancel, err := c.prepareContext(ctx)
	if err != nil {
		return nil, err
	}
	defer cancel()

	if req == nil {
		req = &pb.SearchRequest{}
	}
	return c.rpc.Search(callCtx, req, c.mergeCallOptions(opts)...)
}

// Login performs the Databasa login/auth handshake on the current gRPC channel.
func (c *Client) Login(ctx context.Context, apiKey string, opts ...grpc.CallOption) error {
	token := strings.TrimSpace(apiKey)
	if token == "" {
		return ErrEmptyAPIKey
	}
	_, err := c.LoginRPC(ctx, &wrapperspb.StringValue{Value: token}, opts...)
	return err
}

// CreateCollection is a convenience wrapper around CreateCollectionRPC.
func (c *Client) CreateCollection(ctx context.Context, name string, dimension uint32, metric Metric, opts ...grpc.CallOption) error {
	_, err := c.CreateCollectionRPC(ctx, &pb.CreateCollectionRequest{
		Name:      name,
		Dimension: dimension,
		Metric:    metric,
	}, opts...)
	return err
}

// DeleteCollection is a convenience wrapper around DeleteCollectionRPC.
func (c *Client) DeleteCollection(ctx context.Context, name string, opts ...grpc.CallOption) error {
	_, err := c.DeleteCollectionRPC(ctx, &pb.DeleteCollectionRequest{
		Name: name,
	}, opts...)
	return err
}

// ListCollections returns collection metadata for all collections.
func (c *Client) ListCollections(ctx context.Context, opts ...grpc.CallOption) ([]*pb.CollectionInfo, error) {
	resp, err := c.ListCollectionsRPC(ctx, &pb.ListCollectionsRequest{}, opts...)
	if err != nil {
		return nil, err
	}
	return resp.Collections, nil
}

// CreateIndex is a convenience wrapper around CreateIndexRPC.
func (c *Client) CreateIndex(ctx context.Context, collection string, m, efConstruction uint32, opts ...grpc.CallOption) error {
	_, err := c.CreateIndexRPC(ctx, &pb.CreateIndexRequest{
		Collection:     collection,
		M:              m,
		EfConstruction: efConstruction,
	}, opts...)
	return err
}

// DropIndex is a convenience wrapper around DropIndexRPC.
func (c *Client) DropIndex(ctx context.Context, collection string, opts ...grpc.CallOption) error {
	_, err := c.DropIndexRPC(ctx, &pb.DropIndexRequest{
		Collection: collection,
	}, opts...)
	return err
}

// Insert inserts or overwrites a single vector by key.
func (c *Client) Insert(ctx context.Context, collection, key string, embedding []float32, opts ...grpc.CallOption) error {
	_, err := c.InsertRPC(ctx, &pb.InsertRequest{
		Collection: collection,
		Key:        key,
		Embedding:  embedding,
	}, opts...)
	return err
}

// InsertWithOptions inserts or overwrites a single vector with optional write metadata.
func (c *Client) InsertWithOptions(ctx context.Context, collection, key string, embedding []float32, writeOpts WriteOptions, opts ...grpc.CallOption) error {
	rpcCtx := withWriteMetadata(ctx, writeOpts)
	_, err := c.InsertRPC(rpcCtx, &pb.InsertRequest{
		Collection: collection,
		Key:        key,
		Embedding:  embedding,
	}, opts...)
	return err
}

// BatchInsert upserts multiple vectors in a single RPC call.
func (c *Client) BatchInsert(ctx context.Context, collection string, items []BatchItem, opts ...grpc.CallOption) (uint64, error) {
	pbItems := make([]*pb.BatchInsertItem, 0, len(items))
	for _, item := range items {
		pbItems = append(pbItems, &pb.BatchInsertItem{
			Key:       item.Key,
			Embedding: item.Embedding,
		})
	}

	resp, err := c.BatchInsertRPC(ctx, &pb.BatchInsertRequest{
		Collection: collection,
		Items:      pbItems,
	}, opts...)
	if err != nil {
		return 0, err
	}
	return resp.Inserted, nil
}

// BatchInsertWithOptions upserts multiple vectors with optional write metadata.
func (c *Client) BatchInsertWithOptions(ctx context.Context, collection string, items []BatchItem, writeOpts WriteOptions, opts ...grpc.CallOption) (uint64, error) {
	pbItems := make([]*pb.BatchInsertItem, 0, len(items))
	for _, item := range items {
		pbItems = append(pbItems, &pb.BatchInsertItem{
			Key:       item.Key,
			Embedding: item.Embedding,
		})
	}

	rpcCtx := withWriteMetadata(ctx, writeOpts)
	resp, err := c.BatchInsertRPC(rpcCtx, &pb.BatchInsertRequest{
		Collection: collection,
		Items:      pbItems,
	}, opts...)
	if err != nil {
		return 0, err
	}
	return resp.Inserted, nil
}

// Get fetches one vector by key.
func (c *Client) Get(ctx context.Context, collection, key string, opts ...grpc.CallOption) (*pb.GetResponse, error) {
	return c.GetRPC(ctx, &pb.GetRequest{
		Collection: collection,
		Key:        key,
	}, opts...)
}

// Delete removes one vector by key.
func (c *Client) Delete(ctx context.Context, collection, key string, opts ...grpc.CallOption) error {
	_, err := c.DeleteRPC(ctx, &pb.DeleteRequest{
		Collection: collection,
		Key:        key,
	}, opts...)
	return err
}

// Search performs similarity search and returns ordered results from the server.
func (c *Client) Search(ctx context.Context, collection string, embedding []float32, topK uint32, searchOpts SearchOptions, opts ...grpc.CallOption) ([]*pb.SearchResult, error) {
	rpcCtx := withSearchMetadata(ctx, searchOpts)
	resp, err := c.SearchRPC(rpcCtx, &pb.SearchRequest{
		Collection:       collection,
		Embedding:        embedding,
		TopK:             topK,
		EfSearch:         searchOpts.EfSearch,
		IncludeEmbedding: searchOpts.IncludeEmbedding,
	}, opts...)
	if err != nil {
		return nil, err
	}
	return resp.Results, nil
}

func (c *Client) prepareContext(ctx context.Context) (context.Context, context.CancelFunc, error) {
	if c == nil || c.rpc == nil {
		return nil, nil, ErrNilClient
	}

	if ctx == nil {
		ctx = context.Background()
	}

	if c.callTimeout <= 0 {
		return ctx, func() {}, nil
	}

	if _, hasDeadline := ctx.Deadline(); hasDeadline {
		return ctx, func() {}, nil
	}

	callCtx, cancel := context.WithTimeout(ctx, c.callTimeout)
	return callCtx, cancel, nil
}

func (c *Client) mergeCallOptions(callOpts []grpc.CallOption) []grpc.CallOption {
	if len(c.callOptions) == 0 && len(callOpts) == 0 {
		return nil
	}

	opts := make([]grpc.CallOption, 0, len(c.callOptions)+len(callOpts))
	opts = append(opts, c.callOptions...)
	opts = append(opts, callOpts...)
	return opts
}

func withWriteMetadata(ctx context.Context, writeOpts WriteOptions) context.Context {
	if writeOpts.CreatedAtUnixMilli == nil {
		return ctx
	}
	return metadata.AppendToOutgoingContext(
		contextOrBackground(ctx),
		insertCreatedAtUnixMilliHeader,
		strconv.FormatInt(*writeOpts.CreatedAtUnixMilli, 10),
	)
}

func withSearchMetadata(ctx context.Context, searchOpts SearchOptions) context.Context {
	if searchOpts.MinSimilarity == nil {
		return ctx
	}
	return metadata.AppendToOutgoingContext(
		contextOrBackground(ctx),
		searchMinSimilarityHeader,
		strconv.FormatFloat(float64(*searchOpts.MinSimilarity), 'g', -1, 32),
	)
}

func contextOrBackground(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}
