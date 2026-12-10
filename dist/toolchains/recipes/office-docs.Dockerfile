# office-docs — document tooling for the docx/pptx/xlsx/pdf skills: zip for
# OOXML package surgery, the Python document libraries (python-pptx, pypdf,
# pdfplumber, reportlab, markitdown) and the Node document libraries (docx,
# pptxgenjs, plus react/react-dom/react-icons/sharp for the pptx
# icon/thumbnail renderer). Self-contained by design (spec §2/§3: runtime
# content is the unit's boundary): Pillow, pandas, numpy and openpyxl are
# installed here too, because markitdown's xlsx path and the pptx thumbnail
# script need them even in a set without python-science; libgomp1 backs
# onnxruntime (pulled in by markitdown's magika sniffer). PyYAML lives here
# rather than in base or python-science: its only consumer is skill-creator's
# quick_validate.py, and carrying it here costs no existing image a rebuild.
# apt is exempt from the pins; pip/npm pins are exact — bumps arrive via the
# update-flow rewrites. The npm globals sit under /usr/lib/node_modules
# (invisible to dpkg -L and pip RECORD) — declared below as extras — and
# NODE_PATH makes them resolvable by require() from any project directory.
# extra: /usr/lib/node_modules/docx
# extra: /usr/lib/node_modules/pptxgenjs
# extra: /usr/lib/node_modules/react
# extra: /usr/lib/node_modules/react-dom
# extra: /usr/lib/node_modules/react-icons
# extra: /usr/lib/node_modules/sharp
# extra: /usr/lib/node_modules/@img
USER root
ENV NODE_PATH=/usr/lib/node_modules
RUN apt-get update && apt-get install -y --no-install-recommends \
        zip libgomp1 \
    && rm -rf /var/lib/apt/lists/*

RUN pip3 install --break-system-packages --no-cache-dir \
        python-pptx==1.0.2 pypdf==7.3.1 pdfplumber==0.11.11 \
        reportlab==5.1.3 defusedxml==0.7.1 lxml==6.2.1 xlrd==2.0.2 \
        markitdown==0.1.10 PyYAML==6.0.4 \
        pillow==13.0.0 pandas==3.1.2 numpy==2.5.5 openpyxl==3.1.5

RUN npm install -g \
        docx@9.16.2 \
        pptxgenjs@4.0.1 \
        react@19.3.1 \
        react-dom@19.3.1 \
        react-icons@5.7.0 \
        sharp@0.35.6
