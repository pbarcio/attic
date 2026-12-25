FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X github.com/pbarcio/attic/internal/app.Version=$VERSION" -o /attic .

FROM alpine:3.25
# vips makes the small pictures: of photos (also the iPhone's), and of the first page of a PDF
RUN apk add --no-cache vips-tools vips-heif vips-poppler font-liberation ca-certificates tzdata && mkdir /files /data && chown 1000:1000 /files /data
COPY --from=build /attic /usr/local/bin/attic
USER 1000:1000
ENV FILES_DIR=/files DATA_DIR=/data PORT=8080
VOLUME ["/files", "/data"]
EXPOSE 8080
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s CMD ["attic", "health"]
ENTRYPOINT ["attic"]
