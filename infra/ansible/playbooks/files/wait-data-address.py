"""Wait until a data service can bind its configured IPv4 address."""
import errno
import socket
import sys
import time

address = sys.argv[1]
while True:
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as probe:
        try:
            probe.bind((address, 0))
            break
        except OSError as error:
            if error.errno != errno.EADDRNOTAVAIL:
                raise
    time.sleep(1)
