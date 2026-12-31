FROM python:3.13-alpine
COPY bookings.py panel.html /app/

# The only folder that is kept.
RUN mkdir -p /data && chown 1000:1000 /data
VOLUME /data
WORKDIR /data
USER 1000:1000
ENTRYPOINT ["python3", "/app/bookings.py"]
