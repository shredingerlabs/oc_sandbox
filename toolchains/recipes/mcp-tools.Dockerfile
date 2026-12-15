# mcp-tools — Model Context Protocol authoring toolchains (mcp-builder): the
# Python SDK (pip mcp) and the TypeScript packages — sdk (build servers),
# server (the reference/all-in-one server library) and inspector (the CLI that
# drives a server's UI; npx would also work, the global install just avoids a
# per-use download). Runtime content is the unit's boundary; the node runtime
# itself stays in the base. Pins are exact — bumps arrive via the update-flow
# rewrites. The npm globals sit under
# /usr/lib/node_modules (invisible to dpkg -L and pip RECORD) — declared below
# as extras, together with the three bins the inspector package installs.
# NODE_PATH makes the npm globals resolvable by require() from any project
# directory.
# extra: /usr/lib/node_modules/@modelcontextprotocol
# extra: /usr/bin/mcp-inspector
# extra: /usr/bin/inspector
# extra: /usr/bin/mcpdo
USER root
ENV NODE_PATH=/usr/lib/node_modules
RUN pip3 install --break-system-packages --no-cache-dir \
        mcp==2.3.0

RUN npm install -g \
        @modelcontextprotocol/sdk@1.32.2 \
        @modelcontextprotocol/server@2.5.0 \
        @modelcontextprotocol/inspector@2.18.0
