# pi-agent — the Pi coding-agent CLI (@earendil-works/pi-coding-agent, spec
# toolchain-sets §3): a global npm install of the pinned package with install
# scripts skipped, baked PI_OFFLINE=1 (no pi.dev startup calls — version
# check and model-catalog refresh stay off inside the sandbox), and a
# BUILD-time assertion that the base's node runtime satisfies the package's
# engines floor (Node >= 22.19.0 — the base ships a floating node 22.x, so
# the assertion is the load-bearing check; an older node fails the build
# loudly instead of degrading at run time). The package needs no system deps
# beyond the node runtime already in the base. The npm tree and the bin
# symlink are invisible to dpkg -L and pip RECORD — author-declared extras
# (npm's global prefix is /usr, so the tree lands under /usr/lib/node_modules
# and the bin symlink at /usr/bin/pi). The pin is exact — bumps arrive via
# the update-flow rewrites.
# extra: /usr/lib/node_modules/@earendil-works
# extra: /usr/bin/pi
USER root
ENV PI_OFFLINE=1
RUN node -e 'const [maj, min] = process.versions.node.split(".").map(Number); if (maj < 22 || (maj === 22 && min < 19)) { console.error("pi-agent: base Node " + process.versions.node + " is below the required 22.19.0"); process.exit(1); }'
RUN npm install -g @earendil-works/pi-coding-agent@1.10.0 --ignore-scripts
