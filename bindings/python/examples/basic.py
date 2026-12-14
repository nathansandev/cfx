"""Parse a CONF document and print its port."""

from cfx import Mode, parse_bytes

with parse_bytes(b"port = 8080\n", Mode.CONF) as config:
    print(config.lookup("port").string)
