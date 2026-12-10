# node-dev — npm global dev tools: typescript, jest, pnpm, corepack,
# better-sqlite3 (spec toolchain-sets §3). The node runtime itself stays in
# the base. Globals land under /usr/lib/node_modules (nodesource npm prefix
# /usr) — invisible to dpkg -L and pip RECORD, so they are declared as
# author-declared extras for the payload dump. Versions are exact pins;
# bumps arrive via the update-flow rewrites.
# extra: /usr/lib/node_modules/typescript
# extra: /usr/lib/node_modules/@typescript
# extra: /usr/lib/node_modules/jest
# extra: /usr/lib/node_modules/pnpm
# extra: /usr/lib/node_modules/corepack
# extra: /usr/lib/node_modules/better-sqlite3
# extra: /usr/bin/tsc
# extra: /usr/bin/jest
# extra: /usr/bin/pnpm
# extra: /usr/bin/pnpx
# Each extra above names a whole npm tree; the dump captures a declared
# directory recursively, so this recipe's content bump re-addresses the
# component that predates that fix.
USER root
RUN npm install -g \
        typescript@7.0.2 \
        jest@30.5.2 \
        pnpm@12.26.0 \
        corepack@0.36.0 \
        better-sqlite3@13.2.0
