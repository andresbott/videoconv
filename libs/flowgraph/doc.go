// Package flowgraph is a small, domain-agnostic node-graph engine.
//
// A consumer registers node types (sources, transforms, sinks and value
// properties) in a Registry, and the registry validates graphs built from
// them: unknown types, bad settings, miswired edges, cycles, missing wires and
// unreachable sinks. Nodes exchange a single stream of items of the consumer's
// type T and any number of plain values (text, number, bool, path, list of
// strings). A value input may be optional: it shadows the node's setting of
// the same name, which applies until a wire replaces it (see Port.Optional).
// A node may have several stream outputs and sends each item down one of
// them; an error output carries the items the node failed (see Port.Error).
// A failed item on a wired error output continues there as a handled
// failure, which does not make the report fail (see NodeType and Report).
package flowgraph
