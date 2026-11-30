# python-science — the scientific python stack via pip: numpy, scipy,
# matplotlib, pandas, openpyxl, pillow (spec toolchain-sets §3); shared by
# the matlab and latex bundles. Exact pins — bumps arrive via the
# update-flow rewrites.
USER root
RUN pip3 install --break-system-packages --no-cache-dir \
        numpy==2.5.5 scipy==1.18.1 matplotlib==3.11.2 \
        pandas==3.1.1 openpyxl==3.1.5 pillow==13.0.0
