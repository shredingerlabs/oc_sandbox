# Advisory Registry Lookups and the Pin Splice (Recipe Tools Table)

The recipe editor gains a **tools table**: every version-pinned tool parsed from the recipe with an editable version field and a per-recipe **Search latest** button. Parsing is a thin read-only layer beside the lint — it reuses the pin grammar `LintRecipe` already enforces (pip `==x.y.z`, npm `@x.y.z`, rustup `--default-toolchain`, version-embedded github release URLs); apt packages render as one suite-pinned line (their pin is the suite — no field, no lookup). An **Apply** is an in-place splice of the exact pin anchor through the unchanged save pipeline — lint → write-once snapshot → atomic write → follow-up GC — so the recipe text stays the only registry (no version field is stored anywhere; the content hash re-addresses the image exactly as with any manual edit). The version field refuses anything beyond a clean version token (it is spliced into a shell command), and a splice refuses when the anchor no longer parses to the same tool (the recipe changed since the render). The lookups are strictly user-triggered and strictly advisory — pypi.org, registry.npmjs.org, the GitHub releases API (rustup rides rust-lang/rust): the first WebUI outbound calls beyond the app self-update check. They fill the latest column and never write, never gate, never ride a build — recipes still refuse release-API URLs, build-time egress stays direct-from-source.

## Considered Options

- **A structured version store / model-generated recipes**: replaces the recipe file as the registry — contradicts the bundles-only manifest decision (ADR 0042). Rejected; the table is a view over the recipe text, not a second source of truth.
- **Apply-latest automatically / a "bump all" flow**: silent floating — recipes pin exact versions on purpose. The user reads the per-tool delta and applies deliberately; nothing is ever bumped without an explicit Apply.
- **Lookups in the builder (auto-bump at build)**: build-time release-API queries — exactly what the recipe lint refuses. Rejected.
- **Parse the built image instead of the recipe** (`podman` / dpkg / npm query inside the image): a second parser for the same truth, stale the moment a recipe edit re-addresses the hash. The recipe is the registry — parse it.

## Consequences

- **The WebUI makes short outbound HTTPS calls to package registries on button press** (5s timeout, `User-Agent: oc-sandbox-webui`, the host's proxy environment honored like the build preflight's). Offline hosts render a per-row "lookup failed" and everything else keeps working; a check re-renders the table fragment alone, so an unsaved textarea edit survives it.
- **Extraction covers exactly the lint-accepted pin forms**; anything else (non-github download URLs, unpinned installs outside apt) renders no row — never a lie. The table renders nothing for an invalid recipe (its refusal already renders on the row).
- **Go-only**: the bash helper's parse output feeds the builder and keeps its agreement tests; the tools table feeds the WebUI editor only. No new grammar, no bash twin.

*Rationale: wayfinder ticket "version editor for toolchain recipes" (#191), left open by ADR 0044's consequence list.*
