FROM alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e
RUN apk upgrade --no-cache && apk add --no-cache ca-certificates \
    && addgroup -S trvl \
    && adduser -S -G trvl -h /home/trvl trvl
COPY trvl /usr/local/bin/trvl
COPY LICENSE THIRD-PARTY-LICENSES /usr/share/licenses/trvl/
USER trvl
WORKDIR /home/trvl
ENTRYPOINT ["trvl"]
