# Build stage: compile a static binary.
FROM golang:1.27-alpine AS build
WORKDIR /src

# Download modules first so this layer is cached until go.mod changes.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/shortly ./cmd/shortly

# Runtime stage: only the binary, no shell, no package manager.
FROM scratch
COPY --from=build /out/shortly /shortly

# Numeric non-root user, so Kubernetes can verify runAsNonRoot.
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/shortly"]
