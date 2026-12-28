FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
RUN apk add --no-cache git gcc musl-dev
COPY . .
ENV CGO_ENABLED=1
RUN go test ./... && go build -trimpath -o /api .

FROM alpine:3.23
RUN apk add --no-cache ca-certificates git openssh-client tzdata
WORKDIR /srv
ENV TZ=Asia/Shanghai
COPY --from=build /api /usr/local/bin/api
COPY config.example.yaml config.yaml
COPY github.pub /etc/ssh/ssh_known_hosts
COPY --chmod=755 start.sh /usr/local/bin/start
EXPOSE 8081
ENTRYPOINT ["/usr/local/bin/start"]
