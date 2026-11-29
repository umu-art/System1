FROM flyway/flyway:13.13

ENV FLYWAY_DEFAULT_SCHEMA=public
COPY db/postgres/migrations/ /flyway/sql/

CMD ["migrate"]
