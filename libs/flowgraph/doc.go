// Package flowgraph is a small, domain-agnostic node-graph engine.
//
// A consumer registers node types (sources, transforms, sinks and value
// properties) in a Registry, and the registry validates graphs built from
// them: unknown types, bad settings, miswired edges, cycles, missing wires and
// unreachable sinks. Nodes exchange a single stream of items of the consumer's
// type T and any number of plain values (text, number, bool, path, list of
// strings).
package flowgraph
