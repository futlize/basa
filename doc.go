// Package basa provides a production-oriented Go client for Databasa.
//
// The package is independent from the Databasa server repository: it ships
// its own protobuf contract under `pb/` and only requires network access to a
// Databasa gRPC endpoint.
//
// API layers:
// - RPC methods (`*RPC`) expose full protobuf request/response control.
// - Convenience methods build common requests for collection, index and vector workflows.
//
// Context behavior:
// - Connect performs a blocking dial.
// - When Connect receives a context without deadline, Config.DialTimeout is applied.
// - RPC methods apply Config.CallTimeout only when the call context has no deadline.
package basa
