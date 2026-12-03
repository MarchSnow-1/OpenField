# protocoldata/ — the protocol data snapshot bundled with the repository

This directory holds the protocol data the OpenField server needs at startup, produced by `ofextract` parsing a local client installation and written into `tables.gz`

## What this data is

`tables.gz` is an OFPD container holding the static tables the server actually reads, the protocol descriptors, the config-table descriptors, the display names for items and scenes, and the scene spawn point index

At runtime the server reads only this pre-parsed data, so a fresh clone starts without extracting the client again

## How to generate it

Run this from the repository root:

```bash
go run ./cmd/ofextract -client "/path/to/OverField" -protocoldata "./protocoldata/tables.gz"
```

`-client` points at the local client directory and `-protocoldata` at the container output path

Use read-only mode to review the container contents without writing a file:

```bash
go run ./cmd/ofextract -inspect "./protocoldata/tables.gz"
```

It prints every section as indented JSON to stdout, with raw byte sections reporting their size and sha256 and JSON row-set sections reporting full row data. Saving the inspect output of two generations and diffing them shows which tables this update changed

## Container format

`tables.gz` is an OFPD container, and the format is defined as follows

```
magic           4 bytes     fixed to "OFPD"
container ver   uint16      currently 1, and the reader accepts only versions it supports
source version  varstring   client asset version at generation time, e.g. 2026-11-25-17-28-12
section count   uint16      number of following section entries
──── each section ────
name            varstring   e.g. net_descriptors / cfg_descriptors / tables / texts / scene_assets
type            uint8       1 for raw bytes, 2 for a JSON row set
raw length      uint64      payload byte count after decompression
stored length   uint64      payload byte count after compression
payload                     gzip-compressed bytes
```

Conventions:

- Multi-byte integers are little-endian, and a varstring is a LEB128 unsigned length prefix followed by raw UTF-8 bytes
- A `JSON row set` payload is a JSON object mapping a name to a row array, where each row maps a protobuf field name to a value
- Keys in the `tables` section are `table.subtable`, such as `Item.Item` and `Shop.Pool`, matching the arguments of `LoadSheet(excel, sheet)` one to one
- Keys in the `texts` section are subtable names, currently `StringItemText` and `StringScene`
- Keys in the `scene_assets` section are `SceneConfig` and `MiniGame`
- The reader skips section names and section types it does not recognize, and also ignores unknown fields inside a row, so adding a text section or a field needs no reader change

## When to update it

- Regenerate the container with `ofextract` after the client asset version changes
- After business code starts reading a new table or subtable, add the table name to `protocolTables` in `protocoldata/build.go` and regenerate, otherwise `LoadSheet` degrades silently to a missing table in bundled-data mode
- After regenerating, run `go test -count=1 ./protocoldata/` first to confirm the container parses and every required section is present, then commit `tables.gz` together with the change
- Do not edit `tables.gz` by hand; change the generation logic and regenerate instead
