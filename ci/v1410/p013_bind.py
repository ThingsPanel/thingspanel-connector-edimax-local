#!/usr/bin/env python3
from lab_api import *
import hashlib
admin,tenant=init()
installation=next(e['installation'] for e in api('GET','/api/v1/plugin/catalog',admin) if e['id']=='edimax-local')
assert installation['state']=='enabled'
plugin=api('GET','/api/v1/service/plugin/info',tenant,query={'service_identifier':'edimax-local'})
pid=plugin['id']
form=api('GET','/api/v1/service/access/voucher/form',tenant,query={'service_plugin_id':pid})
assert 'auth_mode' in json.dumps(form)
state={}
for task,mode,port,watts in [('BASIC','basic',10000,125.25),('DIGEST','digest',10001,52.5)]:
    number='edimax-'+hashlib.sha256(('172.31.219.240:'+str(port)).encode()).hexdigest()[:32]
    name='TP819-LAB-P013-'+task
    voucher=json.dumps({'host':'172.31.219.240','port':port,'auth_mode':mode,'user':'fixture-user','password':'fixture-password','interval_seconds':5,'timeout_seconds':4})
    aid=api('POST','/api/v1/service/access',tenant,{'name':name,'service_plugin_id':pid,'voucher':voucher})['id']
    records=api('GET','/api/v1/service/access/device/list',tenant,query={'voucher':voucher,'page':1,'page_size':10})['list']
    assert len(records)==1
    d=records[0];pc=json.loads(d['protocol_config'])
    assert d['device_number']==number==pc['device_number'] and pc['remote_id']==number and not d.get('is_bind',False)
    template=api('POST','/api/v1/device/template',tenant,{'name':name,'description':'synthetic read-only Edimax test'})
    if isinstance(template,dict) and template.get('id'):
        tid=template['id']
    else:
        hits=[x for x in api('GET','/api/v1/device/template',tenant,query={'name':name,'page':1,'page_size':10})['list'] if x.get('name')==name]
        assert len(hits)==1
        tid=hits[0]['id']
    for k,u,typ in [('power_w','W','Number'),('relay_on','','Boolean')]:
        api('POST','/api/v1/device/model/telemetry',tenant,{'data_identifier':k,'data_name':k,'unit':u,'data_type':typ,'read_write_flag':'R','description':'Synthetic fixture field','device_template_id':tid})
    cid=api('POST','/api/v1/device_config',tenant,{'name':name+'-config','device_type':'1','protocol_type':'MQTT','device_conn_type':'B','device_template_id':tid})['id']
    result=api('POST','/api/v1/device/service/access/batch',tenant,{'service_access_id':aid,'device_list':[{'device_name':name,'device_number':number,'device_config_id':cid,'protocol_config':d['protocol_config']}]})
    if isinstance(result,list) and len(result)==1:
        bound=result[0]
    else:
        hits=[r for r in api('GET','/api/v1/device/list',tenant,query={'name':name,'page':1,'page_size':10})['list'] if r.get('name')==name]
        assert len(hits)==1
        bound=hits[0]
    state[task]={'device_id':bound['id'],'device_number':number,'voucher':voucher,'expected':{'power_w':watts,'relay_on':True},'recovery':{'power_w':0,'relay_on':False}}
    save_private('p013-bound-ids.json',state)
assert state['BASIC']['device_id']!=state['DIGEST']['device_id']
print('BIND COMPLETE')
