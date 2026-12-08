# The runner of the manifest rehearsal (ci/rehearsal.sh, .github/workflows/rehearsal.yml): the
# Docker CLI, kind and kubectl. It drives a kind cluster on the host's Docker through the mounted
# socket. Pinned by digest and checksum; bump version, digest and checksums together.
FROM docker:29.10.1-cli@sha256:69ef79e95fbdeeabd2f67a8876030ec5c2742b2a7c7f1c066634d09d05c2c08c
ARG KIND_VERSION=v0.33.0
ARG KIND_SHA256=aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d
ARG KUBECTL_VERSION=v1.37.3
ARG KUBECTL_SHA256=9a1b55af2795b25dd288dbef62387db9b5530087ab918d28c6ad067f2e3cb07c
RUN wget -q -O /usr/local/bin/kind "https://github.com/kubernetes-sigs/kind/releases/download/${KIND_VERSION}/kind-linux-amd64" \
 && echo "${KIND_SHA256}  /usr/local/bin/kind" | sha256sum -c - \
 && wget -q -O /usr/local/bin/kubectl "https://dl.k8s.io/release/${KUBECTL_VERSION}/bin/linux/amd64/kubectl" \
 && echo "${KUBECTL_SHA256}  /usr/local/bin/kubectl" | sha256sum -c - \
 && chmod +x /usr/local/bin/kind /usr/local/bin/kubectl
WORKDIR /work
