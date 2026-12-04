FROM golang:1.26-alpine AS build
WORKDIR /src
COPY . .
RUN CGO_ENABLED=0 go build -buildvcs=false -mod=vendor -trimpath -ldflags="-s -w" -o /out/temurupa .
FROM alpine:3.23
RUN apk add --no-cache ca-certificates && addgroup -S temu && adduser -S -G temu temu
COPY --from=build /out/temurupa /usr/local/bin/temurupa
USER temu
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/temurupa"]
