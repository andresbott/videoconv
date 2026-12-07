# videoconv container image. Built by goreleaser (dockers_v2 in .goreleaser.yaml),
# which places the prebuilt static binary at $TARGETPLATFORM/videoconv in the build
# context — this file does not compile anything.
FROM alpine:3.22

# ca-certificates for outbound HTTPS (e.g. Postgres with SslMode verify-full),
# tzdata for TZ=, ffmpeg for ffprobe (load folder probes its files with it).
RUN apk add --no-cache ca-certificates tzdata ffmpeg \
    && addgroup -S -g 1000 videoconv \
    && adduser -S -D -H -u 1000 -G videoconv -h /var/lib/videoconv videoconv \
    && mkdir -p /var/lib/videoconv /data \
    && chown videoconv:videoconv /var/lib/videoconv /data

ARG TARGETPLATFORM
COPY $TARGETPLATFORM/videoconv /usr/bin/videoconv
COPY zarf/docker/config.yaml /etc/videoconv/config.yaml

USER videoconv
WORKDIR /var/lib/videoconv
VOLUME /var/lib/videoconv
# Your media, the folder picker's root (Files.Roots in config.yaml).
VOLUME /data
EXPOSE 8080

ENTRYPOINT ["/usr/bin/videoconv"]
CMD ["start", "--config", "/etc/videoconv/config.yaml"]
