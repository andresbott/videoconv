// Package ffprobe runs the ffprobe binary on a file and parses what it
// reports: the container format and every stream, with their codecs, sizes,
// rates, flags and tags. It does nothing more: deciding what the streams mean
// is up to the caller.
//
// ffprobe prints several numbers as strings, and "N/A" or nothing when it does
// not know them; Parse turns them into numbers, and an unknown one is 0.
package ffprobe
