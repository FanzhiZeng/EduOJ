"""Read-only cutover checks. Authenticate once per role and reuse across backends."""
import argparse
import getpass
import hashlib
import http.client
import json
import os
import socket
import ssl
from urllib.parse import urlsplit


def require(ok, message):
    if not ok:
        raise RuntimeError(message)


class Backend(http.client.HTTPSConnection):
    """Dial a real server while retaining the VIP's Host, SNI and certificate checks."""

    def __init__(self, vip, address):
        super().__init__(vip, context=ssl.create_default_context(), timeout=12)
        self.address = address
        self._create_connection = self.dial

    def dial(self, _target, timeout, source_address=None):
        return socket.create_connection((self.address, self.port), timeout, source_address)

    def read_api(self, path, token=None, expected=200, login=None, binary=False):
        headers = {}
        if token:
            headers["Authorization"] = "Bearer " + token
        if login:
            headers["Content-Type"] = "application/json"
        self.request("POST" if login else "GET", "/api/v1/" + path,
                     json.dumps(login) if login else None, headers)
        response = self.getresponse()
        body = response.read()
        require(response.status == expected, f"{self.address} {path} HTTP {response.status}")
        if binary:
            if expected == 200:
                require("no-store" in response.getheader("Cache-Control", ""), "asset cache policy")
            return hashlib.sha256(body).hexdigest()
        if expected != 200:
            return None
        result = json.loads(body)
        require(result["code"] == 0, f"{path} failed")
        return result["data"]


def verify(args):
    url = urlsplit(args.url)
    require(url.scheme == "https" and url.hostname and url.port in (None, 443),
            "Use an HTTPS VIP on port 443")
    require(len(set(args.backend_ip)) >= 2, "Supply at least two real server addresses")
    tokens, nodes, baseline = {}, set(), {}
    for address in args.backend_ip:
        connection = Backend(url.hostname, address)
        try:
            get = connection.read_api
            node = get("healthz")["node"]
            require(node not in nodes, "Repeated backend identity")
            nodes.add(node)
            if not tokens:
                for role in ("teacher", "student"):
                    password = os.getenv(f"EDUOJ_VERIFY_{role.upper()}_PASSWORD") or getpass.getpass(f"{role} password: ")
                    tokens[role] = get("auth/login", login={
                        "login": getattr(args, role), "password": password})["access_token"]
            teacher, student = tokens["teacher"], tokens["student"]
            for course in args.course_id:
                base = f"courses/{course}"
                data = get(base, student)
                require(data["role"] == "student" and not data.get("join_code"), "student scope")
                require(get(base + "?view=student", teacher) == data, "student preview mismatch")
                get(base + "?view=student", student, 404)
                get(base + "/gradebook.csv", student, 403)
                matrix = base + "/gradebook/matrix"
                personal, book = get(matrix, student), get(matrix, teacher)
                require(book["class_view"] and not personal["class_view"], "wrong grade scope")
                require(len(personal["rows"]) == 1 and personal["rows"][0] in book["rows"],
                        "student score mismatch")
                require(personal["max_total"] == book["max_total"], "course maximum mismatch")
                attachments = {}
                for lesson in data["lessons"]:
                    asset = lesson.get("asset_id")
                    if asset:
                        path = f"lessons/{lesson['id']}/asset?asset_id={asset}"
                        attachments[path] = get(path, student, binary=True)
                        get(f"assets/{asset}/content", student, 403, binary=True)
                current = (data, personal, book, attachments)
                require(baseline.setdefault(course, current) == current, "backend response mismatch")
                print(f"PASS {node} course={course} grade={personal['rows'][0]['total']}/"
                      f"{book['max_total']} attachments={len(attachments)}")
        finally:
            connection.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", required=True)
    parser.add_argument("--backend-ip", action="append", required=True)
    parser.add_argument("--course-id", type=int, action="append", required=True)
    parser.add_argument("--teacher", default="eduoj_teacher")
    parser.add_argument("--student", default="eduoj_student")
    verify(parser.parse_args())
