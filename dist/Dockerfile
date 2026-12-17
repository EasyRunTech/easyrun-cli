# Image server distribusi CLI: menyajikan install.sh dan program easyrun di
# https://easyrun.io/cli (path /cli di host landing, lewat ingress "web").
#
# Build context = folder dist/ ini, dengan dist/site/ sudah diisi oleh
# .github/workflows/release.yml (lihat README, bagian Rilis):
#   site/install.sh
#   site/latest/<aset>, <aset>.sha256, VERSION
#   site/vX.Y.Z/<aset>, <aset>.sha256
#
# Basis nginx-unprivileged: jalan sebagai non-root (uid 101) di port 8080.
# Pod memakai readOnlyRootFilesystem; nginx hanya menulis ke /tmp (pid + temp)
# yang diisi emptyDir.
FROM nginxinc/nginx-unprivileged:1.27-alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --chown=root:root site/ /usr/share/nginx/html/cli/

EXPOSE 8080
