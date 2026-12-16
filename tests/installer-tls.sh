#!/usr/bin/env bash
export no_proxy=127.0.0.1
set -euo pipefail
umask 077
root=$(mktemp -d)
trap 'rm -rf -- "$root"' EXIT
tmp=$root/tmp
mkdir "$root/pki" "$tmp"
file=$PWD/install.sh
source <(sed -n '/^save_login()/,/^}/p' "$file")
cd "$root"
echo ADMIN_API_TOKEN=dummy >master.env
save_login
[[ $(cat login) == dummy && $(stat -c %a login) == 600 ]]
address=192.0.2.1
issue(){
  source <(sed -n '/^cd pki$/,/^cd "\$root"$/p' "$file")
}
issue
cd pki
for name in panel agent; do
  openssl req -new -key "$name.key" -subj "/CN=$name" -out x.csr
  echo 'subjectAltName=IP:192.0.2.1' >old.ext
  openssl x509 -req -in x.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 1 -extfile old.ext -out "$name.crt"
done
sha256sum *.key ca.crt master.crt >before
cd ..
issue
(cd pki && sha256sum -c before && sha256sum *.crt >after)
issue
(cd pki && sha256sum -c after)
[[ $(find backup.* -name '*.crt' | wc -l) == 2 ]]
unit=$tmp/test.service
make_unit(){
  source <(sed -n '/^if \[\[ -f \$unit \]\]/,/^chmod 644 "\$unit"/p' "$file")
}
VPNSOPR_PORT=18443 make_unit
panel_port=8443
make_unit
[[ $panel_port == 18443 ]]

python3 - <<'PY'
import http.server, ssl, threading, urllib.request
class Health(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
with http.server.HTTPServer(('127.0.0.1',0),Health) as server:
    tls=ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    tls.load_cert_chain('pki/panel.crt','pki/panel.key')
    server.socket=tls.wrap_socket(server.socket,server_side=True)
    thread=threading.Thread(target=server.handle_request,daemon=True)
    thread.start()
    client=ssl.create_default_context(cafile='pki/ca.crt')
    with urllib.request.urlopen(f'https://127.0.0.1:{server.server_port}/',context=client,timeout=5) as response:
        assert response.status==200
    thread.join(timeout=5)
PY
