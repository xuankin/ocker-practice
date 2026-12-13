# --- Stage 1: Builder ---
FROM golang:1.25-alpine AS builder

WORKDIR /src

# Copy go.mod trước để tận dụng Docker layer cache
COPY go.mod ./
RUN go mod download

# Copy source code và build binary tĩnh
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o /out/server .

# --- Stage 2: Runtime ---
FROM alpine:3.21

# Tạo non-root user để tăng bảo mật
RUN addgroup -S appgroup && adduser -S appuser -G appgroup

WORKDIR /app
COPY --from=builder /out/server /app/server

# Tạo thư mục lưu dữ liệu và cấp quyền cho appuser
RUN mkdir -p /data && chown -R appuser:appgroup /data /app

USER appuser

ENV PORT=8080
ENV DATA_DIR=/data
ENV APP_ENV=production

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -qO- http://localhost:8080/health || exit 1

CMD ["./server"]
