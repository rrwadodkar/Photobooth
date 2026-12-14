# --- STAGE 1: Builder ---
FROM golang:1.22-alpine AS builder

# Install git for go mod download
RUN apk add --no-cache git

# Configure Go to use a public proxy during container build
ENV GOPROXY=https://proxy.golang.org,direct
ENV GIT_TERMINAL_PROMPT=0

# Set the working directory inside the container
WORKDIR /app

# Copy go module files first to leverage Docker layer caching
COPY go.mod go.sum ./
RUN go mod download

# Copy Go source code and build the application binary
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /bin/api ./cmd/main.go

# --- STAGE 2: Final Minimal Image ---
FROM alpine:latest

# Install ca-certificates, tzdata, and ffmpeg (video thumbnails & metadata probing)
RUN apk --no-cache add ca-certificates tzdata ffmpeg

# Set the working directory inside the container
WORKDIR /root/

# Copy the compiled binary from the builder stage
COPY --from=builder /bin/api .

# Expose the port the API runs on
EXPOSE 8080

# Command to run the application when the container starts
CMD ["./api"]
