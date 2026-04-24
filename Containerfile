FROM registry.access.redhat.com/ubi9/go-toolset:latest AS builder
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY main.go .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/alertmanager-adapter .

FROM registry.access.redhat.com/ubi9-micro:latest
COPY --from=builder /tmp/alertmanager-adapter /usr/local/bin/alertmanager-adapter
USER 65534:65534
ENTRYPOINT ["/usr/local/bin/alertmanager-adapter"]
