FROM alpine:3.21
WORKDIR /application

COPY /modules/platform/bin/s1-files .

EXPOSE 8080
USER 65534:65534

ENTRYPOINT ["./s1-files"]
