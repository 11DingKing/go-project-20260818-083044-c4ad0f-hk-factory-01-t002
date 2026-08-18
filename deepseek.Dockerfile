FROM golang:1.26

ENV GOTOOLCHAIN=local
ENV PORTOPS_HTTP_PORT=46043
ENV PORTOPS_DATA_DIR=/app/data
ENV PORTOPS_DELIVERY_DIR=/app/data/dropzone

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN go build ./...

EXPOSE 46043

CMD ["bash"]
