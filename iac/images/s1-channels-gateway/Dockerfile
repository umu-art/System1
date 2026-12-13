FROM alpine:3.21

RUN apk add --no-cache ca-certificates
COPY /iac/images/rus-certificates/russian_trusted_root_ca.crt /usr/local/share/ca-certificates/russian_trusted_root_ca.crt
COPY /iac/images/rus-certificates/russian_trusted_sub_ca.crt /usr/local/share/ca-certificates/russian_trusted_sub_ca.crt
RUN update-ca-certificates

WORKDIR /application

COPY /modules/platform/bin/s1-channels-gateway .

EXPOSE 8080
USER 65534:65534

ENTRYPOINT \
  if [ -z "${GOMEMLIMIT:-}" ] && [ -n "${K8S_MEM_LIMIT:-}" ]; then \
    export GOMEMLIMIT=$((K8S_MEM_LIMIT / 100 * 80)); \
  fi; \
  exec ./s1-channels-gateway
