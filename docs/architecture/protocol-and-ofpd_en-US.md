# Protocol and container: frames, redirects, and external data

Inputs and outputs on this line mainly come from outside the process: TCP frames decide what the client says, HTTP decides where the client goes first, and the external container decides which vocabulary the server understands.

They share one principle: the transport layer moves and validates data, while semantic judgment stays with upper layers. Container and table failures split into two tiers: a wholly unusable payload refuses startup, while local absence degrades instead of cascading

## TCP frames move and validate data, routing lives elsewhere

The read loop in `internal/netx/session.go` splits each frame into three fixed parts:

- A two-byte big-endian head length
- The head bytes (a Protobuf message encoded and decoded by the protocol registry)
- The payload bytes

The session layer only recognizes length boundaries and payload content, leaving semantics to upper layers. Unknown message IDs are not rejected at this layer: an unrecognized ID is recorded as unknown, and its decompressed payload is handed upward as-is, with acceptance decided by the engine dispatcher

Length guards complete before allocation, forming three checks:

- A zero or oversized head length stops the stream
- An oversized declared payload length is rejected before reading
- Decompression checks the declared length first and re-checks the actual length after decoding

These checks guard against a small packet declaring a giant decompressed result, while legitimate small packets pass unaffected. Read deadlines are set every round. The send-side compression threshold comes from gateway config and stays independent of frame-head conventions.

The six head fields divide labor as the minimal set for reading wire behavior:

| Field | Role |
| --- | --- |
| Message ID | The routing key, resolving to a message name through the registry, and still delivered upward when unresolved |
| Flag | The lowest bit decides whether the payload is compressed, while other bits change nothing about decompression |
| Body length | The on-wire byte count, which is the compressed length rather than the original length when compressed |
| Sequence ID | The incrementing outbound sequence, fixed at zero for a few early messages as described below |
| Packet ID | Assigned by the sender to pair requests with responses |
| Total pack count | Filled on decode while the send path leaves it unassigned, so a non-zero value should not be assumed symmetric on the send side |

Compression follows one rule by default: decompress when the lowest flag bit is set, and treat other bits under the same rule.

This keeps implementations interoperable as long as they do not claim the lowest bit. When changing compression semantics, add a new flag judgment instead of reusing this bit with a new meaning. The send side compresses and sets the bit only when the payload exceeds a positive threshold. The registry's by-ID body decoder decompresses by the same lowest-bit rule, keeping both paths consistent so tools that bypass the session layer still decode correctly.

On the wire this unpacking and decompression check comes down to a few lines, and decompression runs when the lowest flag bit is set.

```go
headLen := int(binary.BigEndian.Uint16(lenBuf[:]))
headBytes := make([]byte, headLen)
io.ReadFull(br, headBytes)
head, err := s.reg.DecodePacketHead(headBytes)
bodyBytes := make([]byte, head.BodyLen)
io.ReadFull(br, bodyBytes)
plain := bodyBytes
if head.Flag&1 == 1 {
    plain, err = snappy.Decode(nil, bodyBytes)
}
```

The sequence number is a per-session atomically incrementing counter.

Exception: four early reply classes around login and heartbeat stay fixed at zero. This is a client-agreed special case rather than an oversight. When adding new early replies, first confirm whether the client also expects zero instead of assuming incrementing.

Counter wrap-around has no explicit handling. A connection living long enough to reach the boundary keeps sending with wrapped values, so upper-layer deduplication should not assume sequence numbers stay unique.

## Sessions trade queues for non-blocking sends, and overflow disconnects

Each session runs two goroutines: a read goroutine delivering frames in order, and a write goroutine draining a queue of capacity two hundred fifty-six in batches. The batch cap lets frequent small frames merge into fewer writes.

Send entry points are callable from any goroutine and do not block by default: a full queue closes the session and returns an error. A slow consumer gets a disconnect rather than backpressure. This is a deliberate choice: prefer client reconnect over business goroutines blocking alongside.

Closing has two paths:

- Ordinary close stops intake and output at once and runs the underlying close action once
- Kick-offline graceful close first stops enqueueing, waits for queued frames to flush or for a timeout to expire, then disconnects, ensuring a kicked client receives its offline notice frame first

Binding state covers player ID, username, scene, and channel under a read-write lock. The send queue uses its own lock, and the two locks are not held nested. New code that mutates session fields should not invent a third synchronization scheme outside these two locks.

Sessions persist nothing: disconnect discards all binding state, identity recovery comes from token verification at re-login, and the transport layer stores no business state for upper layers.

The log channel is a second gateway built from the same registry and handler. It starts only when two conditions hold: a log listen address is configured, and it differs from the game gateway address. When both addresses are filed identically, the second gateway silently skips startup instead of erroring over a port fight. When a log channel fails to start, check those two values first.

Default outbound logging does not print every response individually:

- Replies with a non-normal status print their body
- Key responses such as login and logout log message and status on one line
- Frequent traffic such as heartbeat and scene sync is explicitly excluded, with exclusion taking priority over error logging

Enabling the debug switch voids these rules and restores full-body output.

## HTTP sends clients to the right place first, and OAuth redirects trust in two layers

The dispatcher in `internal/dispatch/server.go` occupies two listen surfaces:

- The plaintext port carries client startup checks, notices, offline DNS fallback, and static files
- The HTTPS port starts when the OAuth listen config is non-empty and carries the login page

Certificates come in two cases: existing certificate files load as-is, while absent ones generate a self-signed certificate that is persisted when both paths are configured. The extra-hosts setting affects both certificate names and redirect trust, so read that setting by layer before changing it

Routes fall into four audience groups, best reviewed by group when checking response shapes:

| Group | Contents |
| --- | --- |
| Startup delivery | Hot-update and region info, login URL list, notices and notice images, empty force-update config, and the root probe |
| Compatibility fallback | Offline DNS resolution, heartbeat and token checks, and endpoints answering a success-only shape such as role-info confirmation |
| Mobile compatibility | Visitor and account login and registration, initialization and online reporting, plus a success fallback for unmatched subpaths |
| Static files | Resource and photo directories mount when configured non-empty; missing resources can optionally return a 302 to the fallback root, and photo names accept bare digits or digits with an image suffix |

Currently registration and login check the request method, while other handlers ignore it, so do not assume a wrong method gets rejected while debugging.

Two middlewares wrap every route: request logging records method, path, and duration, and an eight-megabyte request body cap surfaces excess as a read error. Photo paths add a filename whitelist on top of path joining, returning not-found for illegal names.

The gateway address handed out at startup comes from the public delivery settings rather than the listen settings. With a loopback value there, the classic symptom appears: local clients connect while remote clients cannot.

The delivered version follows a mapping logic:

- An unreported client version falls back to the config-joined value
- A reported value containing an underscore passes through unchanged

When investigating a force-update popup, inspect these branches first.

The token layer bridges HTTP and TCP:

- With an account store present, the database is treated as authoritative
- Without one, only in-memory maps apply, and a restart empties them

Login without a store rejects outright instead of creating an account on the side; registration alone creates accounts. Passwords store as salted digests compared in constant time, and plaintext does not reach storage.

At TCP login the client carries the token into the verify message, and the engine continues only after the token layer resolves it; otherwise it closes the session with an invalid-token status. A failed HTTP issuance therefore typically surfaces as a second-hop disconnect instead of a first-hop error.

The redirect whitelist is the security core of this line and reads best as two layers, since conflating them is how misconfiguration happens:

- The admission gate applies one check to both the success and cancel redirect parameters: values containing a backslash, carriage return, line feed, or null byte are rejected; scheme-relative addresses are rejected; non-HTTP schemes are rejected; and userinfo-bearing URLs are rejected. Relative paths, loopback hosts, and configured hosts pass when matched, with anything else refused before the page renders
- The credential gate is separate: only the success parameter whose host matches the dedicated callback-host setting may append the credential query string to the redirect target. Relative paths also pass credentials through. An absolute address matching only the certificate extra-hosts list gets truncated before the question mark
- The cancel parameter stays out of the credential gate and serves only to render a cancel button that navigates on click. Login failure likewise does not auto-redirect but stays on the page showing the server message, preventing failure-driven bounces from becoming a phishing springboard

Separating the layers keeps certificate trust from dragging credential trust along: adding a domain for certificate coverage does not by itself leak tokens to that domain, while a callback domain that truly receives tokens must be registered explicitly.

Redirect values enter the page script through JSON escaping rather than string concatenation. Before configuring a callback host, review it as a credential recipient. The current implementation validates hosts without validating paths, so path-level constraints should not be assumed to exist.

## The external OFPD container carries format, data decisions live above

The bundled protocol data package defines the container format plus encoding and decoding, containing no data files and no extraction code from client resources.

The layout follows. Multi-byte integers are little-endian in the main, the exact opposite of the frame head-length byte order, so do not carry endianness assumptions across layers when parsing:

```
magic         4 bytes        "OFPD"
format        uvarint+bytes  semver, e.g. 1.3.0
source        uvarint+bytes  client resource version
producer      uvarint+bytes  extractor version, may be empty
sectionCount  uint16 LE      number of sections
per section:
  name        uvarint+bytes  e.g. net_descriptors / cfg_descriptors
  type        uint8          1 = raw bytes, 2 = JSON rows
  rawLen      uint64 LE      uncompressed length
  compLen     uint64 LE      compressed length
  payload     compLen bytes  gzip stream
known names   net_descriptors, cfg_descriptors, tables, texts, scene_assets
```

Section types come in two classes: raw bytes and JSON row sets. The typical five sections cover network descriptors, config descriptors, config rows, text rows, and scene rows. Rows group by table name, and text keys optionally carry a language prefix, with unprefixed keys as the default.

Readers skip unknown section names, unknown section types, and unknown row fields. Callers recognizing known sections survive format evolution without crashing, while silently losing new capabilities. When a feature goes missing after a container upgrade, first check whether this build recognizes the new section.

Keeping the container external cuts the version coupling apart:

- Descriptors and static tables bind to a specific client version and are produced by the packer from that version before delivery as one bundle
- The server consumes a single self-consistent snapshot instead of updating data with code releases or compiling bulky data into the binary

Early containers with an empty producer version are read under a compatibility rule. Version policy follows semantic rules: a different major version or anything below the supported floor is refused with the target version stated, while a higher minor within the same major is accepted as compatible with unknown additions skipped. Decoding does not return partial results on failure, avoiding a run continued on half a payload.

The startup loading chain runs one way:

- The container path resolves from the command flag first and the config setting second. When both are empty, startup is refused; when a read fails, startup stops with no fallback to empty tables
- The whole container then decodes and its format version validates
- Finally, the same container splits into network descriptors for the protocol registry and config descriptors plus rows for the static table indexes

Version consistency between both sides within one startup comes from this single source, which is the main benefit of delivering one external bundle instead of separate releases. Tooling and test entry points instead look up an environment variable first and a conventional directory second, a lookup strategy that should not be confused with the explicit path policy of real startup.

Within one startup both sides assemble from the same container in four calls:

```go
data, err := protocoldata.LoadFrom(tablesPath)
if err != nil {
    return err
}
if err := protocoldata.CheckSupported(data.FormatVersion()); err != nil {
    return err
}
reg, err := protocol.LoadRegistryBytes(data.NetDescriptors())
if err != nil {
    return err
}
tables, err := gamedata.LoadProtocolData(data)
if err != nil {
    return err
}
```

The container can also be exported into a readable structure for inspecting section contents during integration. Pack writing and export reading are both done by external tooling, and the running process only reads the container without writing back.

## The registry encodes and decodes dynamically from descriptors

The registry in `internal/protocol/registry.go` builds its indexes dynamically from a descriptor set without depending on generated code per message:

- It first locates the message-ID extension on message options
- It then registers every file in dependency-topological order, where a missing frame-head descriptor fails registration outright

The ID index maps between full message names and IDs in both directions. After registration the index stays read-only, lookups run lock-free, and listing opcodes sorts over a copy.

Dynamic encode and decode have three behavioral boundaries:

- Encoding from JSON to Protobuf by ID discards unknown fields, so extra client fields neither error nor survive. When a new field appears swallowed during integration, check the descriptors for that field first
- Decoding an unregistered message by ID returns an unknown marker plus the decompressed raw bytes, letting the transport hand new client messages upward for recording instead of crashing
- Head encoding skips zero values while the total-pack-count field is filled on decode, so this asymmetry between decode filling and send leaving it unassigned should not be misread as packet loss during capture comparisons

By-ID encode and decode converge to this one call group at the caller, with unregistered IDs taking the raw-bytes branch:

```go
name, msg, payload, err := reg.DecodeBody(head.MsgID, head.Flag, bodyBytes)
if err != nil { return err }
if msg == nil { // Unknown_<id>: payload holds the decompressed raw bytes
    _, _ = name, payload
    return nil
}
jsonBytes, err := protocol.MarshalJSON(msg)
if err != nil { return err }
body, err := reg.EncodeJSON(head.MsgID, jsonBytes)
_, _ = name, body
```

Messages that no business handler accepts, but whose names end as requests with an adjacent response-ending ID, can receive a minimal success-only reply generated by the registry.

This fallback keeps clients from hanging on a missing handler, yet it mainly works when both the naming and adjacency conditions hold, so it should not be expected to cover arbitrary unimplemented IDs.

Reflection decoding pays a descriptor lookup and dynamic allocation per packet in exchange for client-side message additions needing only a container swap instead of a server binary release. Book the trade that way when choosing.

## Static tables are read-only indexes, and missing tables degrade in place

The loader in `internal/gamedata/gamedata.go` turns the container into in-memory indexes:

- Config descriptors compile first
- Every loader entry then warms in a fixed order

The order carries dependencies: text backfill depends on item, character, and scene indexes existing first, and unlock lists derive cosmetic items from item tags. The warm order is therefore not freely rearrangeable.

The index body is ID-keyed maps plus ascending ID lists plus reverse indexes by item. Dynamic row messages cache per sheet key. Runtime first-touch lazy row sets take a read-lock fast path and re-check under the write lock. Concurrent first visits decode a sheet once, and failures do not enter the cache.

Read-only behavior comes from phase separation rather than runtime sealing: warming writes indexes from a single goroutine, completed queries then read lock-free, and the remaining in-memory writes are mainly the lazy cache and warning counters.

A requirement for runtime writes into static tables should therefore change the phase model first, instead of writing index maps on query paths.

Missing-table degradation reaches every query entry:

- Warm-phase sheet decode failures only increment a warning counter and log, without stopping startup
- Runtime loads no longer increment that counter, so missing data should be diagnosed from startup warning entries rather than process liveness alone

Query-side degradation:

- Missing rows answer with zero values plus a miss signal
- Missing global config falls back to caller defaults
- Missing localized names fall back to default names
- Missing item tags fall back to a default enum name

Each caller branches on the miss signal. Field reads are equally lenient in returning zero for missing fields, so old code reading newer rows stays safe when row schemas grow additively.

This degradation mainly covers tables and rows inside the container, while container-level conditions still fail hard: a mismatched format, absent required descriptors, or a missing frame-head descriptor all stop startup.

In other words, the outer bundle does not degrade while the inner tables and rows degrade one by one. Operations map onto two tracks: bundle problems mean checking version and path, and single-table problems mean checking warning counts and sheet names.

For how config factors steer delivery and thresholds, see [Storage and config](storage-and-config_en-US.md), and for the global layering see [Architecture overview](overview_en-US.md)
