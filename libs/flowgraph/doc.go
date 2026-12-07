// Package flowgraph is a small, domain-agnostic node-graph engine.
//
// A consumer registers node types (sources, transforms, sinks and value
// properties) in a Registry, and the registry validates graphs built from
// them: unknown types, bad settings, miswired edges, cycles, missing wires and
// unreachable sinks. Nodes exchange a single stream of items of the consumer's
// type T and any number of plain values (text, number, bool, path, list of
// strings). A value input may be optional: it shadows the node's setting of
// the same name, which applies until a wire replaces it (see Port.Optional).
// A number setting may carry a range and a whole-number flag, and any setting
// may be shown only for some values of a select setting (see Setting and
// ShowWhen). A stream port may take its type from a select setting of its
// node, so the type follows the node's value (see Port.TypeFrom and PortType).
// A node may have several stream outputs and sends each item down one of
// them; an error output carries the items the node failed (see Port.Error).
// A failed item on a wired error output continues there as a handled
// failure, which does not make the report fail (see NodeType and Report).
// A transform may join several stream inputs, or a repeatable input whose
// instances are "p_1", "p_2", … (see Port.Repeat and IsJoin); each input of
// a join, plain or instance, takes one wire. A repeatable input marked
// Port.FanIn is the exception: its instances take one wire each, but the
// node is no join and processes each arriving item on its own. The runner
// parks the items that reach a join and, after each source item's traversal, calls its Combine once
// with one item per wired input. A join
// none of whose inputs got the item is skipped: the item went another way. A
// wired input with no item while another got one fails the source item at the
// join, unless the item already failed (a handled failure included); one with
// several items fails it too (see NodeType.Combine and Registry.Run).
//
// A done context stops a run before the next node call, or right after a
// failed one (a source's whole-source Emit error included), handled or not;
// Run then returns ctx.Err() with the report so far.
package flowgraph
