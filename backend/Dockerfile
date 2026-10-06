FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/mallops ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates wget
WORKDIR /app
COPY --from=build /out/mallops /app/mallops
ARG PORT=8080
ENV PORT=${PORT} \
    DATABASE_PATH=/data/mall.db \
    POLICY=dp
EXPOSE ${PORT}
CMD ["/app/mallops"]
