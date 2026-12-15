#include <assert.h>
#include "panel-web-policy.h"
int main(void){
 assert(!web_session_valid(NULL));assert(!web_session_valid("00000000000000000000000000000000"));
 assert(!web_session_valid("123"));assert(!web_session_valid("fffffffffffffffffffffffffffffffZ"));
 assert(web_session_valid("0123456789abcdef0123456789abcdef"));
 assert(web_action_allowed("esim.imei"));assert(!web_action_allowed("esim.exec"));
 assert(web_action_allowed("update.state"));assert(web_action_allowed("update.apply"));assert(web_action_allowed("update.rollback"));
 assert(web_action_allowed("web.update.state"));assert(web_action_allowed("web.update.check"));assert(web_action_allowed("web.update.qualification"));
 assert(!web_action_allowed("update.exec"));assert(!web_action_allowed("web.update.exec"));
 const char *good[]={"{\"action\":\"state\",\"args\":{}}","{\"action\":\"web.clash.diagnose\",\"args\":{}}","{\"action\":\"web.clash.direct_mirror\",\"args\":{}}","{\"action\":\"clash.diagnose\",\"args\":{}}","{\"action\":\"web.update.apply\",\"args\":{\"target\":\"all\",\"confirm_metered\":true}}","{\"action\":\"wifi.relay.connect\",\"args\":{\"password\":\"not-a-real-password\"}}"};
 for(unsigned i=0;i<sizeof(good)/sizeof(*good);i++){cJSON*r=cJSON_Parse(good[i]);assert(web_request_valid(r));cJSON_Delete(r);}
 const char *bad[]={"{}","[]","{\"action\":\"system.power\",\"args\":{}}","{\"action\":\"system.fastboot\",\"args\":{}}","{\"action\":\"exec\",\"args\":{}}","{\"action\":\"state\",\"args\":{},\"fixture\":\"/tmp/x\"}","{\"action\":\"state\",\"args\":{},\"action\":\"state\"}"};
 for(unsigned i=0;i<sizeof(bad)/sizeof(*bad);i++){cJSON*r=cJSON_Parse(bad[i]);assert(!web_request_valid(r));cJSON_Delete(r);}
 return 0;
}
