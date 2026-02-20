// Package basa provides a production-oriented Go client for Databasa.
//
// The package is independent from the Databasa server repository: it ships
// its own protobuf contract under `pb/` and only requires network access to a
// Databasa gRPC endpoint.
//
// API layers:
//   - RPC methods (`*RPC`) expose full protobuf request/response control.
//   - Convenience methods build common requests for collection, index and vector workflows.
//   - Optional metadata helpers expose Databasa extensions such as custom created_at writes
//     and minimum-similarity search filtering.
//   - Authentication uses Databasa.Login on a long-lived gRPC channel.
//
// Context behavior:
// - Connect performs a blocking dial.
// - When Connect receives a context without deadline, Config.DialTimeout is applied.
// - When Config.APIKey is set, Connect performs Login on the established channel.
// - RPC methods apply Config.CallTimeout only when the call context has no deadline.
package basa
