# The toolchain image plus ffmpeg, for the assembly of the journey videos (ci/videos.sh, PLAN V1).
# Playwright's own ffmpeg only writes WebM and cannot cut, join or probe, and the gates need none of
# it, so it lives here and not in ci/toolchain/Dockerfile. Built from the local toolchain tag that
# ci/videos.sh has just built.
ARG TOOLCHAIN=schulkern-toolchain:local
FROM ${TOOLCHAIN}
RUN apt-get -o Acquire::Retries=5 update \
 && apt-get -o Acquire::Retries=5 install -y --no-install-recommends ffmpeg \
 && rm -rf /var/lib/apt/lists/*
