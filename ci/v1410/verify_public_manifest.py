"""Anonymous GHCR index and both child digest verification, no credential output."""
import hashlib, json, urllib.parse, urllib.request

repo = 'thingspanel/thingspanel-connector-edimax-local'
index_pin = 'sha256:f36a61249be2090e9d52f1e7d00e9a3b484e05280c3cadb9d79e15341890d177'
expected = {
    'amd64': ('sha256:2d9988e114e7d0cdc2cdfca458b77d9e29dbcec8d5a95e54554c6c4014cc7b18','sha256:55c78b486af1f5ceee1b52e214abc8c606148232ebf278f07c55ea6c5be0a89f'),
    'arm64': ('sha256:afa6ec690a5a8d5c5dba685cbca5a6431692706929882049e07b19fcf9faf8fe','sha256:8ef42c5ee5836f557bb172a8eeab4b247c66d4d697acd80ee33650eba435b1ce'),
}
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self,*args,**kwargs):
        raise ValueError('unexpected registry redirect')
opener=urllib.request.build_opener(NoRedirect)
query=urllib.parse.urlencode({'service':'ghcr.io','scope':'repository:'+repo+':pull'})
with opener.open('https://ghcr.io/token?'+query,timeout=30) as response:
    token=json.load(response)['token']
def manifest(digest):
    request=urllib.request.Request(f'https://ghcr.io/v2/{repo}/manifests/{digest}',headers={
        'Authorization':'Bearer '+token,
        'Accept': 'application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json',
    })
    with opener.open(request,timeout=30) as response: content=response.read()
    assert 'sha256:'+hashlib.sha256(content).hexdigest()==digest
    return json.loads(content)
index=manifest(index_pin)
for arch,(child,config) in expected.items():
    match=[m for m in index['manifests'] if m.get('platform',{}).get('architecture')==arch and m.get('platform',{}).get('os')=='linux']
    assert len(match)==1 and match[0]['digest']==child
    assert manifest(child)['config']['digest']==config
    print('PASS public linux/'+arch+' child manifest and config pin')
