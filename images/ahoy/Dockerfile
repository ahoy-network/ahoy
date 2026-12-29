# The ahoy program, as it was released. The workflow of a release puts it in
# amd64/ and arm64/, and builds:
#
#   program  only the program: a bot copies it (COPY --from=... /ahoy)
#   runner   what runs the bots of a server, in the Docker of its machine
FROM scratch AS program
ARG TARGETARCH
COPY ${TARGETARCH}/ahoy /ahoy
ENTRYPOINT ["/ahoy"]

FROM docker:28-cli AS runner
ARG TARGETARCH
COPY ${TARGETARCH}/ahoy /usr/local/bin/ahoy
# How the localhost of the machine is called here.
ENV AHOY_RUNNER_LOCALHOST=host.docker.internal
ENTRYPOINT ["ahoy", "runner"]
