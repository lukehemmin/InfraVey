FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY core ./core
COPY proto ./proto
RUN CGO_ENABLED=0 go build -trimpath -o /out/infravey ./core/cmd/infravey

FROM alpine:3.23
COPY --from=build /out/infravey /usr/local/bin/infravey
COPY deployments/core-entrypoint.sh /usr/local/bin/core-entrypoint
ENTRYPOINT ["/bin/sh", "/usr/local/bin/core-entrypoint"]
