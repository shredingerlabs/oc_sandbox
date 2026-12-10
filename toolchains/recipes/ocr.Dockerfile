# ocr — OCR for the pdf skill: the tesseract engine (eng/deu plus the osd
# orientation model) with pytesseract, and pdf2image, which rasterizes via
# pdftoppm — poppler-utils is installed here rather than assumed from
# pdf-tools: runtime content is the unit's boundary (spec §3), so the unit
# works standalone. Pillow rides along for both (image preprocessing).
# apt is exempt from the pins; pip pins are exact — bumps arrive via the
# update-flow rewrites.
USER root
RUN apt-get update && apt-get install -y --no-install-recommends \
        tesseract-ocr tesseract-ocr-eng tesseract-ocr-deu \
        tesseract-ocr-osd poppler-utils \
    && rm -rf /var/lib/apt/lists/*

RUN pip3 install --break-system-packages --no-cache-dir \
        pytesseract==0.3.13 pdf2image==1.17.1 pillow==13.0.0
