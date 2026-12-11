#!/usr/bin/env bash
set -euo pipefail
umask 077
vip=$(python3 -c 'import ipaddress,sys; print(ipaddress.IPv4Address(sys.argv[1]))' "$1")
dir="$HOME/.config/eduoj/m2a/pki"
mkdir -p "$dir"
cd "$dir"
exec 9>issue.lock
flock 9
if [[ ! -e ca.crt ]]; then
  openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 730 \
    -subj "/CN=EduOJ Lab CA $vip" -keyout ca.key -out ca.tmp \
    -addext 'basicConstraints=critical,CA:TRUE,pathlen:0' -addext 'keyUsage=critical,keyCertSign,cRLSign' \
    -addext 'extendedKeyUsage=serverAuth' \
    -addext "nameConstraints=critical,permitted;IP:$vip/255.255.255.255,permitted;DNS:.eduoj.invalid"
  mv ca.tmp ca.crt
fi
openssl x509 -in ca.crt -checkend 86400 -noout
for node in vm2 vm3; do
  if [[ -e "$node.key" && -e "$node.crt" ]] && openssl verify -purpose sslserver -verify_ip "$vip" -CAfile ca.crt "$node.crt" >/dev/null && openssl x509 -in "$node.crt" -checkend 604800 -noout; then continue; fi
  openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$node.eduoj.invalid" -keyout "$node.key.tmp" -out "$node.csr"
  openssl x509 -req -in "$node.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 180 -sha256 -out "$node.crt.tmp" \
    -extfile <(printf '%s\n' 'basicConstraints=critical,CA:FALSE' 'keyUsage=critical,digitalSignature,keyEncipherment' 'extendedKeyUsage=serverAuth' "subjectAltName=IP:$vip")
  openssl verify -purpose sslserver -verify_ip "$vip" -CAfile ca.crt "$node.crt.tmp"
  mv "$node.key.tmp" "$node.key"
  mv "$node.crt.tmp" "$node.crt"
done
