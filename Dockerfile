FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X github.com/pbarcio/attic/internal/app.Version=$VERSION" -o /attic .

FROM alpine:3.25
# vips makes the small pictures: of photos (also the iPhone's), and of the first page of a PDF. poppler takes the words out of PDFs, and
# tesseract reads the pages that are only pictures; below are its languages, in the small size that needs little memory
RUN apk add --no-cache vips-tools vips-heif vips-poppler poppler-utils tesseract-ocr font-liberation ca-certificates tzdata && mkdir /files /data && chown 1000:1000 /files /data
ADD --chmod=644 --checksum=sha256:7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2 https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/eng.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:19d219bbb6672c869d20a9636c6816a81eb9a71796cb93ebe0cb1530e2cdb22d https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/deu.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:ced037562e8c80c13122dece28dd477d399af80911a28791a66a63ac1e3445ca https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/fra.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:6f2e04d02774a18f01bed44b1111f2cd7f3ba7ac9dc4373cd3f898a40ea6b464 https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/spa.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:b8f89e1e785118dac4d51ae042c029a64edb5c3ee42ef73027a6d412748d8827 https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/ita.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:c4932b937207a9514b7514d518b931a99938c02a28a5a5a553f8599ed58b7deb https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/por.traineddata /usr/share/tessdata/
ADD --chmod=644 --checksum=sha256:ced0e5e046a84c908a6aa7accbef9a232c4a5d9a8276691b81c6ee64d02963f6 https://raw.githubusercontent.com/tesseract-ocr/tessdata_fast/4.1.0/nld.traineddata /usr/share/tessdata/
COPY --from=build /attic /usr/local/bin/attic
USER 1000:1000
ENV FILES_DIR=/files DATA_DIR=/data PORT=8080
VOLUME ["/files", "/data"]
EXPOSE 8080
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s CMD ["attic", "health"]
ENTRYPOINT ["attic"]
