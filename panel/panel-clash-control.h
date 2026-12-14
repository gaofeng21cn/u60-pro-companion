/* Mihomo control adapter. Secrets stay in process memory, never in argv or output. */
#include <netinet/in.h>
#include <arpa/inet.h>
#include <sys/socket.h>
#include <sys/time.h>
#include <sys/file.h>
#ifndef CC_ROOT
#define CC_ROOT "/data/u60-clash"
#endif
#ifndef CC_CONFIG
#define CC_CONFIG CC_ROOT "/config.yaml"
#endif
#ifndef CC_API_PORT
#define CC_API_PORT 19090
#endif
#ifndef CC_PROFILE_SCRIPT
#define CC_PROFILE_SCRIPT "/data/u60-panel/network-profile.sh"
#endif
#ifndef CC_PREFS
#define CC_PREFS CC_ROOT "/panel-prefs.json"
#endif
/* Shared device-side preferences. Both the screen control adapter and the
 * authenticated web controller read and write this file, so every update takes
 * an exclusive lock and renames atomically. Only node names and latency
 * numbers are stored; no subscription URL, node URI or credential is copied. */
#define CC_PREFS_FAVORITES 20
#define CC_PREFS_RECENTS 5
#define CC_PREFS_DELAYS 64
static char cc_secret[128];
static int cc_load_secret(void)
{
	char line[512];
	FILE *f = fopen(CC_CONFIG, "r");
	if (!f)
		return -1;
	while (fgets(line, sizeof(line), f)) {
		char *p = !strncmp(line, "secret:", 7) ? line : NULL;
		if (!p)
			continue;
		p += 7;
		while (*p == ' ' || *p == '"' || *p == '\'')
			p++;
		snprintf(cc_secret, sizeof(cc_secret), "%s", p);
		p = cc_secret + strlen(cc_secret);
		while (p > cc_secret && (p[-1] == '\n' || p[-1] == '\r' || p[-1] == '"' || p[-1] == '\'' || p[-1] == ' '))
			*--p = 0;
		fclose(f);
		return 0;
	}
	fclose(f);
	return -1;
}
static int cc_http_to(const char *method,const char *path,const char *body,char *out,int outsz,int timeout_sec)
{
 int fd=-1,result=-1,status=0;size_t used=0,sent=0;char *req=NULL,*wire=NULL;
 struct sockaddr_in addr={0};struct timeval tv={.tv_sec=timeout_sec<2?2:timeout_sec};
 if(out && outsz>0)out[0]=0;
 fd=socket(AF_INET,SOCK_STREAM,0);if(fd<0)return -1;
 setsockopt(fd,SOL_SOCKET,SO_RCVTIMEO,&tv,sizeof(tv));setsockopt(fd,SOL_SOCKET,SO_SNDTIMEO,&tv,sizeof(tv));
 addr.sin_family=AF_INET;addr.sin_port=htons(CC_API_PORT);addr.sin_addr.s_addr=htonl(INADDR_LOOPBACK);
 if(connect(fd,(struct sockaddr *)&addr,sizeof(addr))<0)goto done;
 if(asprintf(&req,"%s %s HTTP/1.0\r\nHost: 127.0.0.1\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: %zu\r\nConnection: close\r\n\r\n%s",method,path,cc_secret,body?strlen(body):0,body?body:"")<0)goto done;
 size_t length=strlen(req);
 while(sent<length){ssize_t n=send(fd,req+sent,length-sent,0);if(n<0&&errno==EINTR)continue;if(n<=0)goto done;sent+=(size_t)n;}
 wire=malloc(524289);if(!wire)goto done;
 while(used<524288){ssize_t n=read(fd,wire+used,524288-used);if(n<0&&errno==EINTR)continue;if(n<0)goto done;if(!n)break;used+=(size_t)n;}
 if(used==524288)goto done;wire[used]=0;
 char *sep=strstr(wire,"\r\n\r\n");if(!sep || sscanf(wire,"HTTP/%*s %d",&status)!=1 || status<200 || status>=300)goto done;
 *sep=0;char *data=sep+4;size_t count=used-(size_t)(data-wire);
 if(strcasestr(wire,"Transfer-Encoding: chunked")){
  char *r=data,*w=data,*end=data+count;int complete=0;
  while(r<end){char *tail;unsigned long n=strtoul(r,&tail,16);if(tail==r)goto done;char *nl=strstr(tail,"\r\n");if(!nl)goto done;r=nl+2;if(!n){complete=1;break;}if(n>(unsigned long)(end-r)||end-r-(long)n<2)goto done;memmove(w,r,n);w+=n;r+=n;if(r[0]!='\r'||r[1]!='\n')goto done;r+=2;}
  if(!complete)goto done;count=(size_t)(w-data);
 }
 const char *cl=strcasestr(wire,"\r\nContent-Length:");if(cl && !strcasestr(wire,"Transfer-Encoding: chunked")){char *tail;unsigned long declared=strtoul(cl+17,&tail,10);if(tail==cl+17||declared!=count)goto done;}
 if(out && outsz>0){if(count>=(size_t)outsz)goto done;memcpy(out,data,count);out[count]=0;}
 result=(int)count;
 done:free(req);free(wire);close(fd);return result;
}
static int cc_http(const char *method, const char *path, const char *body, char *out, int outsz)
{
	return cc_http_to(method, path, body, out, outsz, 2);
}
static void cc_urlenc(const char *in, char *out, int outsz)
{
	static const char *hex = "0123456789ABCDEF";
	int o = 0;
	while (*in && o < outsz - 4) {
		unsigned char c = (unsigned char)*in++;
		if ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~')
			out[o++] = (char)c;
		else {
			out[o++] = '%';
			out[o++] = hex[c >> 4];
			out[o++] = hex[c & 15];
		}
	}
	out[o] = 0;
}

static cJSON *cc_get(const char *path) {
 char *buf=malloc(1048576); if(!buf)return NULL;
 if(!cc_secret[0])cc_load_secret();
 int n=cc_http("GET",path,NULL,buf,1048576);
 cJSON *j=n>0?cJSON_Parse(buf):NULL; free(buf); return j;
}
/* Read-only coverage receipt from the network owner. Returns NULL when the
 * helper cannot answer, which must never be reported as a healthy takeover. */
static cJSON *cc_verify(void)
{
 static cJSON *cached;static long cached_at;long now=(long)time(NULL);
 /* The screen refreshes state every 10s; the receipt is a shell round trip.
   * Reuse it briefly so routine snapshots stay cheap, then re-read. */
 if(cached&&now-cached_at<15)return cJSON_Duplicate(cached,1);
 cJSON_Delete(cached);cached=NULL;
 char out[2048];char *av[]={"network-profile.sh","verify",NULL};
 if(!run_cmd(CC_PROFILE_SCRIPT,av,NULL,out,sizeof(out)))return NULL;
 cached=cJSON_Parse(out);cached_at=now;
 return cached?cJSON_Duplicate(cached,1):NULL;
}
static double cc_num(const cJSON *j,const char *key) {
 const cJSON *v=jget(j,key);return cJSON_IsNumber(v)?v->valuedouble:0;
}
static int cc_write(const char *method,const char *path,const cJSON *j) {
 char *body=j?cJSON_PrintUnformatted(j):NULL;char resp[8192];
 if(!cc_secret[0])cc_load_secret();
 int n=cc_http_to(method,path,body,resp,sizeof(resp),8);free(body);return n>=0;
}
static cJSON *cc_item(cJSON *items,const char *id,const char *label,const char *value,const char *type,const char *action) {
 cJSON *i=cJSON_CreateObject();cJSON_AddStringToObject(i,"id",id);cJSON_AddStringToObject(i,"label",label);
 cJSON_AddStringToObject(i,"value",value?value:"");cJSON_AddStringToObject(i,"type",type);
 cJSON_AddStringToObject(i,"action",action?action:"");cJSON_AddBoolToObject(i,"enabled",1);cJSON_AddItemToArray(items,i);return i;
}
static void cc_arg(cJSON *i,const char *key,const char *value) {
 cJSON *a=jget(i,"args");if(!a){a=cJSON_CreateObject();cJSON_AddItemToObject(i,"args",a);}cJSON_AddStringToObject(a,key,value);
}
static cJSON *cc_choice(cJSON *choices,const char *label,const char *key,const char *value) {
 cJSON *c=cJSON_CreateObject(),*a=cJSON_CreateObject();cJSON_AddStringToObject(c,"label",label);cJSON_AddStringToObject(a,key,value);cJSON_AddItemToObject(c,"args",a);cJSON_AddItemToArray(choices,c);return c;
}
static cJSON *cc_section(cJSON *root,const char *id,const char *title) {
 cJSON *sections=jget(root,"sections");if(!sections){sections=cJSON_CreateArray();cJSON_AddItemToObject(root,"sections",sections);}
 cJSON *s=cJSON_CreateObject(),*items=cJSON_CreateArray();cJSON_AddStringToObject(s,"id",id);cJSON_AddStringToObject(s,"title",title);cJSON_AddItemToObject(s,"items",items);cJSON_AddItemToArray(sections,s);return items;
}
static cJSON *cc_field(cJSON *fields,const char *key,const char *label,const char *value,const char *kind) {
 cJSON *f=cJSON_CreateObject();cJSON_AddStringToObject(f,"key",key);cJSON_AddStringToObject(f,"label",label);cJSON_AddStringToObject(f,"value",value);cJSON_AddStringToObject(f,"kind",kind);cJSON_AddBoolToObject(f,"required",1);cJSON_AddItemToArray(fields,f);return f;
}
static void cc_option(cJSON *choices,const char *label,const char *value) {
 cJSON *o=cJSON_CreateObject();cJSON_AddStringToObject(o,"label",label);cJSON_AddStringToObject(o,"value",value);cJSON_AddItemToArray(choices,o);
}
static void cc_rule_fields(cJSON *item,const char *rule,cJSON *proxies) {
 char copy[512];snprintf(copy,sizeof(copy),"%s",rule?rule:"DOMAIN-SUFFIX,example.com,DIRECT");
 char *type=copy,*pattern=strchr(copy,','),*policy=NULL;
 if(pattern){*pattern++=0;policy=strchr(pattern,',');if(policy)*policy++=0;}
 if(!pattern||!policy)return;
 char *opt=strchr(policy,',');if(opt)*opt=0;
 cJSON *fields=cJSON_CreateArray();cJSON_AddItemToObject(item,"fields",fields);
 cJSON *f=cc_field(fields,"type","规则类型",type,"choice"),*choices=cJSON_CreateArray();cJSON_AddItemToObject(f,"choices",choices);
 cc_option(choices,"域名后缀","DOMAIN-SUFFIX");cc_option(choices,"完整域名","DOMAIN");cc_option(choices,"IPv4 网段","IP-CIDR");cc_option(choices,"IPv6 网段","IP-CIDR6");
 cc_field(fields,"pattern","域名或网段",pattern,"text");
 f=cc_field(fields,"policy","处理方式",policy,"choice");choices=cJSON_CreateArray();cJSON_AddItemToObject(f,"choices",choices);
 cc_option(choices,"直连","DIRECT");cc_option(choices,"拒绝","REJECT");cJSON *p;
 cJSON_ArrayForEach(p,proxies)if(jget(p,"all")&&p->string)cc_option(choices,p->string,p->string);
}
/* Local rules are stored as a clearly marked block in the existing rules list.
 * The source configuration is never copied to stdout or a workstation. */
static char *cc_readfile(const char *path) {
 FILE *f=fopen(path,"rb");if(!f)return NULL;fseek(f,0,SEEK_END);long n=ftell(f);rewind(f);
 if(n<0||n>2097152){fclose(f);return NULL;}char *s=calloc((size_t)n+1,1);if(s && fread(s,1,(size_t)n,f)!=(size_t)n){free(s);s=NULL;}fclose(f);return s;
}
static int cc_atomic(const char *path,const char *s) {
 char tmp[256];snprintf(tmp,sizeof(tmp),"%s.panel-%ld",path,(long)getpid());
 int fd=open(tmp,O_WRONLY|O_CREAT|O_EXCL,0600);if(fd<0)return 0;size_t n=strlen(s),done=0;
 while(done<n){ssize_t w=write(fd,s+done,n-done);if(w<0&&errno==EINTR)continue;if(w<=0)break;done+=(size_t)w;}
 int ok=done==n && fsync(fd)==0;close(fd);if(ok)ok=rename(tmp,path)==0;if(!ok)unlink(tmp);return ok;
}
static cJSON *cc_local_rules(void) {
 cJSON *a=cJSON_CreateArray();char *config=cc_readfile(CC_CONFIG);if(!config)return a;
 char *begin=strstr(config,"  # U60-PANEL-RULES-BEGIN\n"),*end=begin?strstr(begin,"  # U60-PANEL-RULES-END"):NULL;
 if(begin&&end){char *save,*ln=strtok_r(begin,"\n",&save);while(ln&&ln<end){int enabled=!strncmp(ln,"  - ",4);int disabled=!strncmp(ln,"  # off - ",10);if(enabled||disabled){const char *p=ln+(enabled?4:10);cJSON *r=cJSON_CreateObject();cJSON_AddStringToObject(r,"rule",p);cJSON_AddBoolToObject(r,"enabled",enabled);cJSON_AddItemToArray(a,r);}ln=strtok_r(NULL,"\n",&save);}}
 free(config);return a;
}
static int cc_persist_mode(const char *mode) {
 char *old=cc_readfile(CC_CONFIG);if(!old)return 0;
 char *line=!strncmp(old,"mode:",5)?old:strstr(old,"\nmode:");if(!line){free(old);return 0;}if(*line=='\n')line++;
 char *end=strchr(line,'\n');if(!end)end=old+strlen(old);
 size_t cap=strlen(old)+40;char *next=malloc(cap);if(!next){free(old);return 0;}
 size_t prefix=(size_t)(line-old);memcpy(next,old,prefix);snprintf(next+prefix,cap-prefix,"mode: %s%s",mode,end);
 int ok=cc_atomic(CC_CONFIG,next);char value[24];snprintf(value,sizeof(value),"%s\n",mode);
 if(ok&&!cc_atomic(CC_ROOT "/mode",value)){cc_atomic(CC_CONFIG,old);ok=0;}free(next);free(old);return ok;
}
static int cc_reload(void) {
 cJSON *b=cJSON_CreateObject();cJSON_AddStringToObject(b,"path",CC_CONFIG);int ok=cc_write("PUT","/configs?force=true",b);cJSON_Delete(b);return ok;
}
#define CC_MAX_LOCAL_RULES 100
static int cc_direct_domain_pattern(const char *rule,char *out,size_t outsz) {
 if(!rule||!out||outsz<4)return 0;
 char copy[512];
 if(snprintf(copy,sizeof(copy),"%s",rule)>=(int)sizeof(copy))return 0;
 char *type=copy,*pattern=strchr(copy,','),*policy=NULL;
 if(!pattern)return 0;
 *pattern++=0;
 policy=strchr(pattern,',');
 if(!policy)return 0;
 *policy++=0;
 char *opt=strchr(policy,',');
 if(opt)*opt=0;
 if(strcmp(policy,"DIRECT")!=0)return 0;
 int is_suffix=!strcmp(type,"DOMAIN-SUFFIX");
 if(!is_suffix&&strcmp(type,"DOMAIN")!=0)return 0;
 while(*pattern=='.')pattern++;
 if(!*pattern)return 0;
 for(const unsigned char *p=(const unsigned char *)pattern;*p;p++){
  if(*p<=32||*p==','||*p=='#'||*p=='\''||*p=='"'||*p=='\\')return 0;
 }
 int n=snprintf(out,outsz,"%s%s",is_suffix?"+.":"",pattern);
 return n>0&&(size_t)n<outsz;
}
static const char *cc_find_top_key(const char *cfg,const char *key_nl) {
 size_t klen=strlen(key_nl);
 if(!strncmp(cfg,key_nl,klen))return cfg;
 size_t cap=klen+2;
 char *needle=malloc(cap);
 if(!needle)return NULL;
 needle[0]='\n';memcpy(needle+1,key_nl,klen+1);
 const char *hit=strstr(cfg,needle);
 free(needle);
 return hit?hit+1:NULL;
}
static const char *cc_find_section_end(const char *start) {
 const char *p=start;
 while(*p){
  const char *nl=strchr(p,'\n');
  const char *next=nl?nl+1:p+strlen(p);
  unsigned char c=(unsigned char)*p;
  if(c!='\0'&&c!=' '&&c!='\t'&&c!='#'&&c!='\n'&&c!='\r')return p;
  if(!nl)return next;
  p=next;
 }
 return p;
}
static const char *cc_find_dns_subkey(const char *cfg,const char *subkey_nl,const char **dns_end_out) {
 const char *dns=cc_find_top_key(cfg,"dns:\n");
 if(!dns)return NULL;
 const char *dns_body=dns+5;
 const char *dns_end=cc_find_section_end(dns_body);
 if(dns_end_out)*dns_end_out=dns_end;
 size_t klen=strlen(subkey_nl);
 const char *scan=dns+4;
 const char *hit=strstr(scan,subkey_nl);
 if(!hit||hit>=dns_end)return NULL;
 const char *ins=hit+klen;
 return ins<=dns_end?ins:NULL;
}
static const char *cc_find_subkey_end(const char *sub_start,const char *dns_end) {
 const char *p=sub_start;
 while(p<dns_end){
  const char *nl=strchr(p,'\n');
  const char *next=(nl&&nl<dns_end)?nl+1:dns_end;
  if(p+2<dns_end&&p[0]==' '&&p[1]==' '){
   unsigned char c=(unsigned char)p[2];
   if(c!=' '&&c!='\t'&&c!='#'&&c!='\n'&&c!='\r')return p;
  }
  p=next;
 }
 return dns_end;
}
static int cc_find_marked_block(const char *sub_start,const char *sub_end,const char *begin_mk,const char *end_mk,const char **blk_begin,const char **blk_end) {
 *blk_begin=NULL;*blk_end=NULL;
 size_t blen=strlen(begin_mk),elen=strlen(end_mk);
 const char *b=strstr(sub_start,begin_mk);
 if(b&&b>=sub_end)b=NULL;
 const char *e=strstr(sub_start,end_mk);
 if(e&&e>=sub_end)e=NULL;
 if((b&&!e)||(!b&&e))return 0;
 if(b&&e){
  if(e<b+blen)return 0;
  *blk_begin=b;
  *blk_end=e+elen;
 }
 return 1;
}
static int cc_replace_span(char **buf,const char *from,const char *to,const char *ins) {
 size_t prefix=(size_t)(from-*buf),inslen=strlen(ins),suffix=strlen(to);
 char *out=malloc(prefix+inslen+suffix+1);
 if(!out)return 0;
 memcpy(out,*buf,prefix);
 memcpy(out+prefix,ins,inslen);
 memcpy(out+prefix+inslen,to,suffix+1);
 free(*buf);
 *buf=out;
 return 1;
}
static int cc_policy_has_key(const char *sub_start,const char *sub_end,const char *skip_begin,const char *skip_end,const char *pat) {
 size_t plen=strlen(pat);
 const char *p=sub_start;
 while(p<sub_end){
  const char *nl=strchr(p,'\n');
  const char *next=(nl&&nl<sub_end)?nl+1:sub_end;
  if(skip_begin&&p>=skip_begin&&p<skip_end){p=next;continue;}
  const char *q=p;
  while(q<next&&(*q==' '||*q=='\t'))q++;
  if(q<next&&*q!='#'&&*q!='\n'&&*q!='\r'){
   size_t line_len=(size_t)(next-q);
   if((line_len>plen+1&&!strncmp(q,pat,plen)&&q[plen]==':')||
      (line_len>plen+3&&(q[0]=='\''||q[0]=='"')&&!strncmp(q+1,pat,plen)&&q[1+plen]==q[0]&&q[2+plen]==':')){
    return 1;
   }
  }
  p=next;
 }
 return 0;
}
static int cc_sync_direct_dns(char **cfg_ptr,cJSON *rules) {
 char patterns[CC_MAX_LOCAL_RULES][260];
 int npats=0;
 cJSON *r;
 cJSON_ArrayForEach(r,rules){
  if(!cJSON_IsTrue(jget(r,"enabled")))continue;
  char pat[260];
  if(!cc_direct_domain_pattern(jstr(r,"rule"),pat,sizeof(pat)))continue;
  int dup=0;
  for(int i=0;i<npats;i++){if(!strcmp(patterns[i],pat)){dup=1;break;}}
  if(!dup&&npats<CC_MAX_LOCAL_RULES){snprintf(patterns[npats],sizeof(patterns[npats]),"%s",pat);npats++;}
 }
 const char *dns_end=NULL;
 const char *ins=cc_find_dns_subkey(*cfg_ptr,"\n  fake-ip-filter:\n",&dns_end);
 int has_fakeip=ins!=NULL;
 if(ins){
  const char *sub_end=cc_find_subkey_end(ins,dns_end);
  const char *blk_begin=NULL,*blk_end=NULL;
  if(!cc_find_marked_block(ins,sub_end,"    # U60-PANEL-FAKEIP-BEGIN\n","    # U60-PANEL-FAKEIP-END\n",&blk_begin,&blk_end))return 0;
  const char *span_start=blk_begin?blk_begin:ins;
  const char *span_end=blk_begin?blk_end:ins;
  if(npats>0){
   size_t cap=(size_t)npats*280+128,used=0;
   char *block=malloc(cap);
   if(!block)return 0;
   used+=(size_t)snprintf(block+used,cap-used,"    # U60-PANEL-FAKEIP-BEGIN\n");
   for(int i=0;i<npats;i++)used+=(size_t)snprintf(block+used,cap-used,"    - '%s'\n",patterns[i]);
   snprintf(block+used,cap-used,"    # U60-PANEL-FAKEIP-END\n");
   int ok=cc_replace_span(cfg_ptr,span_start,span_end,block);
   free(block);
   if(!ok)return 0;
  }else if(blk_begin){
   if(!cc_replace_span(cfg_ptr,span_start,span_end,""))return 0;
  }
 }
 dns_end=NULL;
 ins=cc_find_dns_subkey(*cfg_ptr,"\n  nameserver-policy:\n",&dns_end);
 if(ins){
  const char *sub_end=cc_find_subkey_end(ins,dns_end);
  const char *blk_begin=NULL,*blk_end=NULL;
  if(!cc_find_marked_block(ins,sub_end,"    # U60-PANEL-DNS-BEGIN\n","    # U60-PANEL-DNS-END\n",&blk_begin,&blk_end))return 0;
  const char *span_start=blk_begin?blk_begin:ins;
  const char *span_end=blk_begin?blk_end:ins;
  size_t cap=(size_t)npats*360+128,used=0;
  char *block=malloc(cap);
  if(!block)return 0;
  int emitted=0;
  used+=(size_t)snprintf(block+used,cap-used,"    # U60-PANEL-DNS-BEGIN\n");
  for(int i=0;i<npats;i++){
   if(cc_policy_has_key(ins,sub_end,blk_begin,blk_end,patterns[i]))continue;
   used+=(size_t)snprintf(block+used,cap-used,"    '%s': [https://dns.alidns.com/dns-query, https://doh.pub/dns-query]\n",patterns[i]);
   emitted++;
  }
  snprintf(block+used,cap-used,"    # U60-PANEL-DNS-END\n");
  if(emitted>0){
   int ok=cc_replace_span(cfg_ptr,span_start,span_end,block);
   free(block);
   if(!ok)return 0;
  }else{
   free(block);
   if(blk_begin&&!cc_replace_span(cfg_ptr,span_start,span_end,""))return 0;
  }
 }
 const char *sniffer=cc_find_top_key(*cfg_ptr,"sniffer:\n");
 static const char managed_sniffer[]=
  "sniffer:\n"
  "  # U60-PANEL-SNIFFER-MANAGED\n"
  "  enable: true\n"
  "  parse-pure-ip: true\n"
  "  override-destination: false\n"
  "  sniff:\n"
  "    HTTP:\n"
  "      ports: [80]\n"
  "    TLS:\n"
  "      ports: [443]\n"
  "  skip-domain:\n"
  "    - 'Mijia Cloud'\n"
  "    - '+.push.apple.com'\n"
  "  # U60-PANEL-SNIFFER-END\n";
 if(sniffer){
  const char *sn_end=cc_find_section_end(sniffer+9);
  const char *mgr=strstr(sniffer,"  # U60-PANEL-SNIFFER-MANAGED\n");
  if(mgr&&mgr<sn_end){
   const char *mgr_end=strstr(mgr,"  # U60-PANEL-SNIFFER-END\n");
   if(!mgr_end||mgr_end>=sn_end)return 0;
   if(npats==0){
    if(!cc_replace_span(cfg_ptr,sniffer,sn_end,""))return 0;
   }
  }
 }else if(has_fakeip&&npats>0){
  const char *rules_key=cc_find_top_key(*cfg_ptr,"rules:\n");
  if(!rules_key)return 0;
  if(!cc_replace_span(cfg_ptr,rules_key,rules_key,managed_sniffer))return 0;
 }
 return 1;
}
static int cc_save_rules(cJSON *rules) {
 char *old=cc_readfile(CC_CONFIG);if(!old)return 0;
 char *rules_start=!strncmp(old,"rules:\n",7)?old:strstr(old,"\nrules:\n");if(!rules_start){free(old);return 0;}if(*rules_start=='\n')rules_start++;
 char *insert=rules_start+7,*begin=strstr(insert,"  # U60-PANEL-RULES-BEGIN\n"),*end=begin?strstr(begin,"  # U60-PANEL-RULES-END\n"):NULL;
 if((begin&&!end)||(!begin&&end)){free(old);return 0;}
 char *tail=insert;if(begin){if(begin!=insert){free(old);return 0;}tail=end+strlen("  # U60-PANEL-RULES-END\n");}
 size_t cap=strlen(old)+cJSON_GetArraySize(rules)*600+128;char *next=calloc(cap,1);if(!next){free(old);return 0;}
 size_t used=(size_t)(insert-old);memcpy(next,old,used);used+=snprintf(next+used,cap-used,"  # U60-PANEL-RULES-BEGIN\n");
 cJSON *r;cJSON_ArrayForEach(r,rules)used+=snprintf(next+used,cap-used,"  %s%s\n",cJSON_IsTrue(jget(r,"enabled"))?"- ":"# off - ",jstr(r,"rule"));
 snprintf(next+used,cap-used,"  # U60-PANEL-RULES-END\n%s",tail);
 if(!cc_sync_direct_dns(&next,rules)){free(next);free(old);return 0;}
 const char *tmp=CC_ROOT "/.panel-check.yaml";int ok=cc_atomic(tmp,next);
 char *argv[]={CC_ROOT "/mihomo","-t","-d",CC_ROOT,"-f",(char*)tmp,NULL};
 /* Validation success is the exit status, not the length of progress output.
  * Drain without retaining logs, which may contain subscription details. */
 if(ok)ok=run_cmd(argv[0],argv,NULL,NULL,1);
 if(ok)ok=cc_atomic(CC_CONFIG,next);
 if(ok&&!cc_reload()){cc_atomic(CC_CONFIG,old);cc_reload();ok=0;}
 if(ok)(void)cc_write("POST","/cache/dns/flush",NULL);
 unlink(tmp);free(next);free(old);return ok;
}
static int cc_safe_token(const char *s,size_t max) {
 if(!s||!*s||strlen(s)>max)return 0;for(const unsigned char*p=(const unsigned char*)s;*p;p++)if(*p<32||*p==','||*p=='#'||*p=='\''||*p=='"'||*p=='\\')return 0;return 1;
}
/* Shared device-side preferences. Both the screen adapter and the
 * authenticated web controller read and write this file, so every update takes
 * an exclusive lock and renames atomically. Only node names and latency numbers
 * are stored; no subscription URL, node URI or credential is copied. */
static cJSON *cc_prefs_lock(int exclusive,int *fd_out)
{
	int fd=open(CC_PREFS ".lock",O_CREAT|O_RDWR|O_CLOEXEC|O_NOFOLLOW,0600);
	cJSON *j=NULL;char *raw=NULL;
	*fd_out=-1;
	if(fd<0)return NULL;
	for(int tries=0;tries<40;tries++){
		if(flock(fd,exclusive?LOCK_EX:LOCK_SH|LOCK_NB)==0)break;
		if(!exclusive){close(fd);return NULL;}
		struct timespec t={0,25000000};nanosleep(&t,NULL);
	}
	raw=cc_readfile(CC_PREFS);
	j=raw?cJSON_Parse(raw):NULL;
	free(raw);
	if(!cJSON_IsObject(j)){cJSON_Delete(j);j=cJSON_CreateObject();}
	cJSON *favorites=jget(j,"favorites"),*recents=jget(j,"recents"),*delays=jget(j,"delays");
	if(!cJSON_IsArray(favorites)){cJSON_DeleteItemFromObjectCaseSensitive(j,"favorites");cJSON_AddArrayToObject(j,"favorites");}
	if(!cJSON_IsArray(recents)){cJSON_DeleteItemFromObjectCaseSensitive(j,"recents");cJSON_AddArrayToObject(j,"recents");}
	if(!cJSON_IsObject(delays)){cJSON_DeleteItemFromObjectCaseSensitive(j,"delays");cJSON_AddObjectToObject(j,"delays");}
	*fd_out=fd;
	return j;
}
static void cc_prefs_unlock(int fd){if(fd>=0){flock(fd,LOCK_UN);close(fd);}}
static int cc_prefs_save(cJSON *j)
{
	char *text=cJSON_PrintUnformatted(j);int ok=0;
	if(text){ok=cc_atomic(CC_PREFS,text);memset(text,0,strlen(text));free(text);}
	return ok;
}
static cJSON *cc_prefs(void)
{
	int fd=-1;cJSON *j=cc_prefs_lock(0,&fd);
	if(!j){cc_prefs_unlock(fd);return cJSON_CreateObject();}
	cc_prefs_unlock(fd);
	return j;
}
static int cc_prefs_toggle_favorite(const char *name)
{
	if(!cc_safe_token(name,512))return 0;
	int fd=-1;cJSON *j=cc_prefs_lock(1,&fd);
	if(!j){cc_prefs_unlock(fd);return 0;}
	cJSON *favorites=jget(j,"favorites"),*out=cJSON_CreateArray();
	int removed=0;cJSON *item;
	cJSON_ArrayForEach(item,favorites){
		if(!cJSON_IsString(item))continue;
		if(!strcmp(item->valuestring,name)){removed=1;continue;}
		cJSON_AddItemToArray(out,cJSON_CreateString(item->valuestring));
	}
	if(!removed){
		cJSON_Delete(out);out=cJSON_CreateArray();
		cJSON_AddItemToArray(out,cJSON_CreateString(name));
		cJSON_ArrayForEach(item,favorites){
			if(!cJSON_IsString(item)||!strcmp(item->valuestring,name))continue;
			if(cJSON_GetArraySize(out)>=CC_PREFS_FAVORITES)break;
			cJSON_AddItemToArray(out,cJSON_CreateString(item->valuestring));
		}
	}
	cJSON_ReplaceItemInObjectCaseSensitive(j,"favorites",out);
	int ok=cc_prefs_save(j);
	cJSON_Delete(j);cc_prefs_unlock(fd);
	return ok?1:0;
}
static void cc_prefs_promote_name(const char *key,const char *name,int cap)
{
	if(!cc_safe_token(name,512))return;
	int fd=-1;cJSON *j=cc_prefs_lock(1,&fd);
	if(!j){cc_prefs_unlock(fd);return;}
	cJSON *list=jget(j,key),*out=cJSON_CreateArray();
	cJSON_AddItemToArray(out,cJSON_CreateString(name));
	cJSON *item;
	cJSON_ArrayForEach(item,list){
		if(!cJSON_IsString(item)||!item->valuestring[0]||!strcmp(item->valuestring,name))continue;
		if(cJSON_GetArraySize(out)>=cap)break;
		cJSON_AddItemToArray(out,cJSON_CreateString(item->valuestring));
	}
	cJSON_ReplaceItemInObjectCaseSensitive(j,key,out);
	cc_prefs_save(j);cJSON_Delete(j);cc_prefs_unlock(fd);
}
static void cc_prefs_record_delay(const char *name,int ms)
{
	if(ms<=0||!cc_safe_token(name,512))return;
	int fd=-1;cJSON *j=cc_prefs_lock(1,&fd);
	if(!j){cc_prefs_unlock(fd);return;}
	cJSON *delays=jget(j,"delays"),*entry=cJSON_CreateObject();
	cJSON_AddNumberToObject(entry,"ms",ms);
	cJSON_AddNumberToObject(entry,"at",(double)time(NULL));
	/* cJSON_ReplaceItemInObjectCaseSensitive only replaces an existing child; it
	 * returns false when the parent object is still empty, which would silently
	 * drop every first measurement. Delete-then-add covers both cases. */
	cJSON_DeleteItemFromObjectCaseSensitive(delays,name);
	cJSON_AddItemToObject(delays,name,entry);
	while(cJSON_GetArraySize(delays)>CC_PREFS_DELAYS){
		cJSON *first=delays->child;if(!first)break;
		cJSON_DeleteItemFromObjectCaseSensitive(delays,first->string);
	}
	cc_prefs_save(j);cJSON_Delete(j);cc_prefs_unlock(fd);
}
static int cc_prefs_delay(const cJSON *prefs,const char *name)
{
	cJSON *entry=jget(jget(prefs,"delays"),name);
	return cJSON_IsObject(entry)?(int)cc_num(entry,"ms"):0;
}
static int cc_prefs_favorite(const cJSON *prefs,const char *name)
{
	cJSON *item;cJSON_ArrayForEach(item,jget(prefs,"favorites"))if(cJSON_IsString(item)&&!strcmp(item->valuestring,name))return 1;
	return 0;
}
/* Bounded, secret-free operation history. Only the action name, outcome and
 * time are kept; no URL, node URI, credential or request body is recorded. */
#define CC_PREFS_HISTORY 20
static void cc_prefs_record(const char *action,int ok,const char *message)
{
	if(!action||!*action||strlen(action)>80)return;
	int fd=-1;cJSON *j=cc_prefs_lock(1,&fd);
	if(!j){cc_prefs_unlock(fd);return;}
	cJSON *history=jget(j,"history");
	if(!cJSON_IsArray(history)){cJSON_DeleteItemFromObjectCaseSensitive(j,"history");history=cJSON_AddArrayToObject(j,"history");}
	cJSON *entry=cJSON_CreateObject();
	cJSON_AddStringToObject(entry,"action",action);
	cJSON_AddBoolToObject(entry,"ok",ok);
	cJSON_AddNumberToObject(entry,"at",(double)time(NULL));
	if(message&&*message){char safe[120];size_t n=strlen(message)<sizeof(safe)-1?strlen(message):sizeof(safe)-1;memcpy(safe,message,n);safe[n]=0;
		for(char*p=safe;*p;p++)if(*p=='\n'||*p=='\r'||*p=='\t')*p=' ';
		cJSON_AddStringToObject(entry,"message",safe);}
	cJSON_InsertItemInArray(history,0,entry);
	while(cJSON_GetArraySize(history)>CC_PREFS_HISTORY)cJSON_DeleteItemFromArray(history,cJSON_GetArraySize(history)-1);
	cc_prefs_save(j);cJSON_Delete(j);cc_prefs_unlock(fd);
}
#include "panel-clash-quota.h"
/* Provider leaves can be absent from the top-level /proxies object. */
static const cJSON *cc_provider_leaf(const cJSON *providers,const char *name) {
 const cJSON *provider,*leaf;cJSON_ArrayForEach(provider,jget(providers,"providers")){
  const cJSON *nodes=jget(provider,"proxies");if(!cJSON_IsArray(nodes))continue;
  cJSON_ArrayForEach(leaf,nodes)if(!strcmp(jstr(leaf,"name"),name)&&!jget(leaf,"now")&&!jget(leaf,"all"))return leaf;
 }
 return NULL;
}
/* Resolve the active/default policy, never an unrelated group's array order.
 * A valid chain visits at most all top-level objects plus one provider leaf. */
static const char *cc_resolve_node(const cJSON *proxies,const cJSON *providers,const char *name) {
 if(!cJSON_IsObject(proxies)||!name||!*name)return NULL;
 int remaining=cJSON_GetArraySize(proxies)+1;
 while(remaining--&&*name){
  if(!strcmp(name,"DIRECT")||!strcmp(name,"REJECT")||!strcmp(name,"REJECT-DROP"))return name;
  const cJSON *p=jget(proxies,name);if(!p)p=cc_provider_leaf(providers,name);
  const cJSON *next=jget(p,"now");if(!cJSON_IsObject(p))return NULL;
  if(next){if(!cJSON_IsString(next)||!next->valuestring[0])return NULL;name=next->valuestring;continue;}
  const char *type=jstr(p,"type");
  if(jget(p,"all")||!*type||!strcmp(type,"Selector")||!strcmp(type,"URLTest")||!strcmp(type,"Fallback")||!strcmp(type,"LoadBalance")||!strcmp(type,"Relay"))return NULL;
  return name;
 }
 return NULL;
}
/* Global mode is only meaningful when GLOBAL resolves to something other than a
 * direct or reject policy. Provider-only leaves are valid targets, so this uses
 * the same resolver as the active-node display. */
static int cc_global_ready(const cJSON *proxies,const cJSON *providers)
{
 const char *leaf=cc_resolve_node(proxies,providers,"GLOBAL");
 return leaf&&strcmp(leaf,"DIRECT")&&strcmp(leaf,"REJECT")&&strcmp(leaf,"REJECT-DROP");
}
static const char *cc_active_node(const cJSON *cfg,const cJSON *proxies,const cJSON *providers,const cJSON *rules) {
 const char *mode=jstr(cfg,"mode");
 if(!strcmp(mode,"direct"))return "DIRECT";
 if(!strcmp(mode,"global"))return cc_resolve_node(proxies,providers,"GLOBAL");
 if(!strcmp(mode,"rule")&&cJSON_IsArray(jget(rules,"rules"))){
  const cJSON *r;cJSON_ArrayForEach(r,jget(rules,"rules"))if(!strcasecmp(jstr(r,"type"),"Match"))return cc_resolve_node(proxies,providers,jstr(r,"proxy"));
 }
 return NULL;
}
/* Only expose the active mode's selectable root; keep rule policies intact. */
static int cc_builtin(const char *name) {
 return !strcmp(name,"DIRECT")||!strcmp(name,"REJECT")||!strcmp(name,"REJECT-DROP")||!strcmp(name,"PASS")||!strcmp(name,"PASS-RULE")||!strcmp(name,"COMPATIBLE");
}
/* Provider metadata entries are not proxy leaves. Mihomo exposes values such
 * as remaining quota and filtered-node counts in the provider's `proxies`
 * array; they must never become selectable screen choices or delay targets. */
static int cc_provider_meta(const char *name) {
 if(!name||!*name)return 1;
 return !strncmp(name,"剩余流量：",15)||!strncmp(name,"套餐到期：",15)||!strncmp(name,"过滤掉",9);
}
static const char *cc_node_group(const cJSON *cfg,const cJSON *proxies,const cJSON *rules) {
 const char *root="";const cJSON *r;
 if(!strcmp(jstr(cfg,"mode"),"global"))root="GLOBAL";
 else if(!strcmp(jstr(cfg,"mode"),"rule"))cJSON_ArrayForEach(r,jget(rules,"rules"))if(!strcasecmp(jstr(r,"type"),"Match")){root=jstr(r,"proxy");break;}
 for(int depth=0;depth<16&&*root;depth++){
  const cJSON *group=jget(proxies,root);if(strcmp(jstr(group,"type"),"Selector")||!cJSON_IsArray(jget(group,"all")))return "";
  const char *selected=jstr(group,"now");const cJSON *nested=jget(proxies,selected);
  if(strcmp(jstr(nested,"type"),"Selector")||!cJSON_IsArray(jget(nested,"all")))return root;
  root=selected;
 }
 return *root?"":"";
}
static void control_clash_sections(cJSON *root) {
 cJSON *items=cc_section(root,"clash","Clash"),*data=jget(root,"data"),*state=cJSON_CreateObject();
 if(!data){data=cJSON_CreateObject();cJSON_AddItemToObject(root,"data",data);}cJSON_AddItemToObject(data,"clash",state);
 /* Installed version and the honest validation scope, read from the release
   * marker the installer writes. Never inferred from the running build. */
 char *release=cc_readfile(CC_ROOT "/../u60-panel/portable-release");
 if(release){char *nl=strchr(release,'\n');if(nl)*nl=0;cJSON_AddStringToObject(state,"release",*release?release:"未知");free(release);}
 cJSON *cfg=cc_get("/configs"),*all=cc_get("/proxies"),*proxies=jget(all,"proxies");int online=cfg&&proxies;
 cJSON_AddBoolToObject(state,"online",online);cJSON_AddStringToObject(state,"mode",jstr(cfg,"mode"));
 cJSON *providers=cc_get("/providers/proxies");
 cJSON *live_rules=!strcmp(jstr(cfg,"mode"),"rule")?cc_get("/rules"):NULL;const char *node=cc_active_node(cfg,proxies,providers,live_rules);
 /* Explicit unknown prevents the UI from reviving a legacy cached node. */
 cJSON_AddStringToObject(state,"node",node?node:"未知");
 /* One verdict for both UIs: "configured" and "core running" are not the same
   * claim as "traffic is really redirected". The receipt is read-only. */
 cJSON *verify=cc_verify(),*red=jget(verify,"redirect");
 const char *profile=jstr(data,"network_profile");
 int verified=cJSON_IsObject(verify),tcp=verified&&cJSON_IsTrue(jget(red,"prerouting_tcp")),dns=verified&&cJSON_IsTrue(jget(red,"dns"));
 cJSON_AddBoolToObject(state,"coverage_checked",verified);
 cJSON_AddBoolToObject(state,"coverage_tcp",tcp);
 cJSON_AddBoolToObject(state,"coverage_dns",dns);
 const char *verdict="direct",*verdict_text="未启用代理，当前直连";
 if(!strcmp(profile,"clash")){
  if(!online){verdict="core_down";verdict_text="代理核心未运行，当前无法代理";}
  else if(!verified){verdict="unverified";verdict_text="已配置代理，转发规则未能核验";}
 else if(tcp&&dns){verdict="takeover";verdict_text=!strcmp(jstr(cfg,"mode"),"global")?"全局代理已接管 IPv4 TCP 与 DNS":"规则代理已接管 IPv4 TCP 与 DNS";}
  else {verdict="partial";verdict_text="转发不完整：TCP 或 DNS 未生效";}
 }else if(!strcmp(profile,"tailscale")){verdict="tailscale";verdict_text="当前为 Tailscale 出口，未启用代理转发";}
 else if(!strcmp(profile,"error")){verdict="error";verdict_text="异常状态：转发可能未阻断，请检查出口";}
 cJSON_AddStringToObject(state,"verdict",verdict);
 cJSON_AddStringToObject(state,"verdict_text",verdict_text);
 int active=online&&!strcmp(jstr(data,"network_profile"),"clash");
 cJSON *i=cc_item(items,"service","代理开关",active?"开启":online?"未接管上网":"关闭","choice","clash.service"),*choices=cJSON_AddArrayToObject(i,"choices");
 cc_choice(choices,"开启代理","operation","start");cc_choice(choices,"关闭代理 · 直连","operation","stop");cJSON_AddBoolToObject(i,"confirm",1);
 i=cc_item(items,"mode","分流模式",!cfg?"服务未启动":!strcmp(jstr(cfg,"mode"),"rule")?"规则分流":!strcmp(jstr(cfg,"mode"),"global")?"全局代理":"旧直连模式 · 请选择","choice","clash.mode");choices=cJSON_AddArrayToObject(i,"choices");
 cc_choice(choices,"规则分流","mode","rule");cc_choice(choices,"全局代理","mode","global");cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(online));
 /* Point out the global-mode trap before the user selects it. */
 if(cfg&&!cc_global_ready(proxies,providers))cJSON_AddStringToObject(i,"reason","全局代理需要先把 GLOBAL 指向可用节点；也可先连接网络测试确认出口。");
 /* When GLOBAL is still DIRECT, offer the repair directly so global mode is
   * reachable without hand-editing configuration. */
 if(cfg&&!cc_global_ready(proxies,providers)){
  cJSON *gt=jget(proxies,"GLOBAL");
  if(!strcmp(jstr(gt,"type"),"Selector")){
   i=cc_item(items,"global-target","全局模式入口",jstr(gt,"now"),"choice","clash.global_target");
   choices=cJSON_AddArrayToObject(i,"choices");
   cJSON *gm;cJSON_ArrayForEach(gm,jget(gt,"all"))if(cJSON_IsString(gm)&&!cc_builtin(gm->valuestring))cc_choice(choices,gm->valuestring,"target",gm->valuestring);
   cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(cJSON_GetArraySize(choices)>0));
  }
 }
 const char *group=cc_node_group(cfg,proxies,live_rules);cJSON *g=jget(proxies,group),*p;
 i=cc_item(items,"node","专线节点",node?node:"服务未启动或策略未知","choice","clash.select");cc_arg(i,"group",group);choices=cJSON_AddArrayToObject(i,"choices");
 cJSON *n;cJSON_ArrayForEach(n,jget(g,"all"))if(cJSON_IsString(n)&&!cc_builtin(n->valuestring)&&!cc_provider_meta(n->valuestring))cc_choice(choices,n->valuestring,"name",n->valuestring);
 cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(!strcmp(jstr(g,"type"),"Selector")&&cJSON_GetArraySize(choices)>0));
 /* Favorites and recents live in the shared device preference file so the
   * screen, the web page and the controller all agree on known-good nodes. */
 cJSON *prefs=cc_prefs();
 cJSON_AddItemToObject(state,"favorites",cJSON_Duplicate(jget(prefs,"favorites"),1));
 cJSON_AddItemToObject(state,"recents",cJSON_Duplicate(jget(prefs,"recents"),1));
 /* Mark whether the current node is already a favorite so the row can offer a
   * clear add/remove action without a second round trip. */
 cJSON_AddBoolToObject(state,"node_favorite",node&&cc_prefs_favorite(prefs,node));
 /* Favorites are a fast path: pick from up to 20 device-local names without
   * scrolling the full node list. Names absent from the live group are skipped
   * so a removed node never becomes an unselectable row. */
 if(cJSON_GetArraySize(jget(prefs,"recents"))){
  i=cc_item(items,"recent","最近使用","快速回到上一个节点","choice","clash.select");cc_arg(i,"group",group);choices=cJSON_AddArrayToObject(i,"choices");
  cJSON *recent;cJSON_ArrayForEach(recent,jget(prefs,"recents")){
   if(!cJSON_IsString(recent)||cc_provider_meta(recent->valuestring))continue;
   int live=0;cJSON_ArrayForEach(n,jget(g,"all"))if(cJSON_IsString(n)&&!strcmp(n->valuestring,recent->valuestring))live=1;
   if(!live)continue;
   int ms=cc_prefs_delay(prefs,recent->valuestring);char label[640];
   if(ms>0)snprintf(label,sizeof(label),"%s · %d ms",recent->valuestring,ms);
   else snprintf(label,sizeof(label),"%s",recent->valuestring);
   cc_choice(choices,label,"name",recent->valuestring);
  }
  cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(cJSON_GetArraySize(choices)>0));
 }
 if(cJSON_GetArraySize(jget(prefs,"favorites"))){
  i=cc_item(items,"favorite","收藏节点","轻点快速切换","choice","clash.select");cc_arg(i,"group",group);choices=cJSON_AddArrayToObject(i,"choices");
  cJSON *fav;cJSON_ArrayForEach(fav,jget(prefs,"favorites")){
   if(!cJSON_IsString(fav)||cc_provider_meta(fav->valuestring))continue;
   int live=0;cJSON_ArrayForEach(n,jget(g,"all"))if(cJSON_IsString(n)&&!strcmp(n->valuestring,fav->valuestring))live=1;
   if(!live)continue;
   int ms=cc_prefs_delay(prefs,fav->valuestring);char label[640];
   if(ms>0)snprintf(label,sizeof(label),"%s · %d ms",fav->valuestring,ms);
   else snprintf(label,sizeof(label),"%s",fav->valuestring);
   cc_choice(choices,label,"name",fav->valuestring);
  }
  cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(cJSON_GetArraySize(choices)>0));
 }
 cJSON_Delete(prefs);
 if(node&&*node&&strcmp(node,"未知")){
  i=cc_item(items,"favorite-current",cJSON_IsTrue(jget(state,"node_favorite"))?"取消收藏当前节点":"收藏当前节点","设备本机保存，两端共享","action","clash.favorite");
  cc_arg(i,"name",node);cJSON_AddBoolToObject(i,"confirm",0);
 }
 cJSON_Delete(live_rules);
 /* Serving state and interception state are separate facts on this screen. */
 cc_item(items,"coverage","代理覆盖",verdict_text,"info",NULL);
 i=cc_item(items,"diagnose","代理覆盖自检","核对转发规则与未代理范围","action","clash.diagnose");cJSON_AddBoolToObject(i,"confirm",0);
 /* One-line summary; the full detail lives in the coverage self-check report.
  * "不代理" alone used to wrap onto a second line and push the row layout. */
 cc_item(items,"scope","未代理","IPv6、UDP 443 已拒绝","info",NULL);
 /* One place that states what has actually been verified on this device. */
 i=cc_item(items,"about","版本与验证范围","查看已安装版本","action","clash.about");cJSON_AddBoolToObject(i,"confirm",0);
 /* Operation history is a report, not a control: it never re-runs anything. */
 if(cJSON_GetArraySize(jget(prefs,"history"))){
  char summary[80];snprintf(summary,sizeof(summary),"%d 条 · 查看结果与时间",cJSON_GetArraySize(jget(prefs,"history")));
  i=cc_item(items,"clash.history","最近操作",summary,"action","clash.history");cJSON_AddBoolToObject(i,"confirm",0);
 }
 i=cc_item(items,"delay","连通延迟","选择节点查看延迟","choice","clash.delay");choices=cJSON_AddArrayToObject(i,"choices");
 /* Use the same choices as the node selector, never its parent group. */
 cJSON_ArrayForEach(n,jget(g,"all"))if(cJSON_IsString(n)&&!cc_builtin(n->valuestring)&&!cc_provider_meta(n->valuestring)){
  int exists=0;cJSON *v;cJSON_ArrayForEach(v,choices)if(!strcmp(jstr(jget(v,"args"),"name"),n->valuestring))exists=1;
  if(!exists)cc_choice(choices,n->valuestring,"name",n->valuestring);
 }
 cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(cJSON_GetArraySize(choices)>0));
 double quota_total=0,quota_remaining=0;int quota_known=0;
 cJSON_ArrayForEach(p,jget(providers,"providers")){if(!p->string||!strcmp(jstr(p,"vehicleType"),"Compatible"))continue;
  i=cc_item(items,p->string,"刷新订阅",p->string,"action","clash.provider");cc_arg(i,"name",p->string);
  cJSON *q=jget(p,"subscriptionInfo");if(cc_num(q,"Total")>0){quota_known=1;double total=cc_num(q,"Total"),used=cc_num(q,"Upload")+cc_num(q,"Download");quota_total+=total;quota_remaining+=total>used?total-used:0;}
 }
 if(!quota_known){cJSON *q=cc_quota();if(cc_num(q,"total")>0){quota_known=1;quota_total=cc_num(q,"total");quota_remaining=cc_num(q,"remaining");cJSON_AddNumberToObject(state,"quota_expire",cc_num(q,"expire"));}cJSON_Delete(q);}if(quota_known){cJSON_AddNumberToObject(state,"quota_remaining",quota_remaining);cJSON_AddNumberToObject(state,"quota_total",quota_total);}
 cJSON *rp=cc_get("/providers/rules");
 i=cc_item(items,"rule-providers","规则集","选择需要更新的规则","choice","clash.rule_provider");choices=cJSON_AddArrayToObject(i,"choices");
 cJSON_ArrayForEach(p,jget(rp,"providers")){if(!p->string)continue;const char *label=!strcmp(p->string,"u60-cn-domain")?"国内域名 · 直连":!strcmp(p->string,"u60-cn-ip")?"国内 IP · 直连":!strcmp(p->string,"u60-foreign-domain")?"国外域名 · 代理":p->string;cc_choice(choices,label,"name",p->string);}
 cJSON_ReplaceItemInObject(i,"enabled",cJSON_CreateBool(cJSON_GetArraySize(choices)>0));
 cJSON *con=cc_get("/connections");if(con){cJSON_AddNumberToObject(state,"upload",cc_num(con,"uploadTotal"));cJSON_AddNumberToObject(state,"download",cc_num(con,"downloadTotal"));}cJSON_AddNumberToObject(state,"connections",cJSON_GetArraySize(jget(con,"connections")));
 char val[100];snprintf(val,sizeof(val),"%d 个连接 · 点按清理",cJSON_GetArraySize(jget(con,"connections")));i=cc_item(items,"connections","当前连接",val,"action","clash.close_connections");cJSON_AddBoolToObject(i,"confirm",1);
 cc_item(items,"dns","清理 DNS 缓存","下次请求重新解析","action","clash.flush_dns");
 i=cc_item(items,"add-rule","添加分流规则","域名 / IP → 直连、代理或拒绝","form","clash.rule_add");cc_rule_fields(i,NULL,proxies);
 cJSON *rules=cc_local_rules();int index=0;cJSON *r;
 cJSON_ArrayForEach(r,rules){char id[48];snprintf(id,sizeof(id),"local-rule-%d",index);i=cc_item(items,id,cJSON_IsTrue(jget(r,"enabled"))?"本地规则 · 已启用":"本地规则 · 已停用",jstr(r,"rule"),"form","clash.rule_edit");cJSON *args=cJSON_CreateObject();cJSON_AddNumberToObject(args,"index",index);cJSON_AddStringToObject(args,"expected_rule",jstr(r,"rule"));cJSON_AddItemToObject(i,"args",args);cc_rule_fields(i,jstr(r,"rule"),proxies);
  cJSON *fields=jget(i,"fields"),*f=cc_field(fields,"operation","操作","save","choice");choices=cJSON_CreateArray();cJSON_AddItemToObject(f,"choices",choices);cc_option(choices,"保存修改","save");cc_option(choices,cJSON_IsTrue(jget(r,"enabled"))?"停用规则":"启用规则","toggle");cc_option(choices,"向前移动","up");cc_option(choices,"向后移动","down");cc_option(choices,"删除规则","delete");index++;
 }
 cJSON_Delete(rules);cJSON_Delete(con);cJSON_Delete(rp);cJSON_Delete(providers);cJSON_Delete(all);cJSON_Delete(cfg);
}
static cJSON *cc_action_inner(const char *action,const cJSON *args) {
 if(strncmp(action,"clash.",6))return NULL;
 if(!cc_secret[0])cc_load_secret();
 int ok=0;char path[2400],enc[1800];cJSON *j=NULL,*result=NULL;
 if(!strcmp(action,"clash.mode")){
  const char *mode=jstr(args,"mode");if(strcmp(mode,"rule")&&strcmp(mode,"global")&&strcmp(mode,"direct"))return reply(0,"无效的代理模式");
  /* Global mode must not silently land on DIRECT: the settings page and the
   * screen both refuse to claim "global proxy" while GLOBAL still resolves to
   * a direct policy. The user picks a node first, then re-applies. */
  if(!strcmp(mode,"global")){cJSON *all=cc_get("/proxies"),*pv=cc_get("/providers/proxies");int ready=cc_global_ready(jget(all,"proxies"),pv);cJSON_Delete(pv);cJSON_Delete(all);
   if(!ready)return reply(0,"全局代理需要先选择可用节点（当前 GLOBAL 指向直连）");}
  j=cc_get("/configs");char previous[24];snprintf(previous,sizeof(previous),"%s",jstr(j,"mode"));cJSON_Delete(j);if(strcmp(previous,"rule")&&strcmp(previous,"global")&&strcmp(previous,"direct"))return reply(0,"无法读取当前模式，未修改");
  j=cJSON_CreateObject();cJSON_AddStringToObject(j,"mode",mode);ok=cc_write("PATCH","/configs",j);cJSON_Delete(j);j=cc_get("/configs");ok=ok&&!strcmp(jstr(j,"mode"),mode);cJSON_Delete(j);
  if(ok&&!cc_persist_mode(mode)){j=cJSON_CreateObject();cJSON_AddStringToObject(j,"mode",previous);int restored=cc_write("PATCH","/configs",j);cJSON_Delete(j);j=cc_get("/configs");restored=restored&&!strcmp(jstr(j,"mode"),previous);cJSON_Delete(j);return reply(0,restored?"模式保存失败，已恢复原运行模式":"模式保存失败，运行模式回退未确认，请刷新核对");}
 }else if(!strcmp(action,"clash.select")){
  const char *group=jstr(args,"group"),*name=jstr(args,"name");if(!*group||strlen(group)>512||strlen(name)>512)return reply(0,"节点名称无效");
  cc_urlenc(group,enc,sizeof(enc));snprintf(path,sizeof(path),"/proxies/%s",enc);j=cc_get(path);cJSON *n;int found=0;cJSON_ArrayForEach(n,jget(j,"all"))if(cJSON_IsString(n)&&!strcmp(n->valuestring,name))found=1;
  int selector=!strcmp(jstr(j,"type"),"Selector");cJSON_Delete(j);if(!found||!selector)return reply(0,"节点已变化，请刷新后重试");
 j=cJSON_CreateObject();cJSON_AddStringToObject(j,"name",name);ok=cc_write("PUT",path,j);cJSON_Delete(j);j=cc_get(path);ok=ok&&!strcmp(jstr(j,"now"),name);cJSON_Delete(j);
  if(ok)cc_prefs_promote_name("recents",name,CC_PREFS_RECENTS);
 }else if(!strcmp(action,"clash.global_target")){
  /* Point GLOBAL at a real policy so global mode can actually proxy. Only the
   * runtime selection changes here; the on-disk config is untouched. */
  const char *target=jstr(args,"target");if(!*target||strlen(target)>512)return reply(0,"请选择有效的策略组");
  j=cc_get("/proxies/GLOBAL");int is_selector=!strcmp(jstr(j,"type"),"Selector");int found=0;cJSON *m;
  cJSON_ArrayForEach(m,jget(j,"all"))if(cJSON_IsString(m)&&!strcmp(m->valuestring,target))found=1;
  cJSON_Delete(j);if(!is_selector)return reply(0,"GLOBAL 不是可手动切换的策略组，未修改");
  if(!found)return reply(0,"策略已变化，请刷新后重试");
  if(!strcmp(target,"DIRECT")||!strcmp(target,"REJECT")||!strcmp(target,"REJECT-DROP"))return reply(0,"该目标仍是直连，无法用于全局代理");
  j=cJSON_CreateObject();cJSON_AddStringToObject(j,"name",target);ok=cc_write("PUT","/proxies/GLOBAL",j);cJSON_Delete(j);
  j=cc_get("/proxies/GLOBAL");ok=ok&&!strcmp(jstr(j,"now"),target);cJSON_Delete(j);
  if(ok)return reply(1,"GLOBAL 已指向所选策略并回读确认；现在可以切换到全局代理");
 }else if(!strcmp(action,"clash.delay")){
  const char *name=jstr(args,"name");if(!*name||strlen(name)>512)return reply(0,"请选择节点");
  cc_urlenc(name,enc,sizeof(enc));snprintf(path,sizeof(path),"/proxies/%s/delay?timeout=5000&url=https%%3A%%2F%%2Fwww.gstatic.com%%2Fgenerate_204",enc);
  char buf[512];int n=cc_http_to("GET",path,NULL,buf,sizeof(buf),7);j=n>0?cJSON_Parse(buf):NULL;int ms=(int)cc_num(j,"delay");cJSON_Delete(j);
  if(ms<=0){
   /* Subscription nodes live in the provider, not in the top-level proxy map,
    * so the per-proxy delay endpoint 404s for them. Those nodes already carry
    * the provider health check's measured history, which is the same kind of
    * connectivity latency, so report that instead of a false failure. */
   cJSON *pv=cc_get("/providers/proxies");const cJSON *leaf=cc_provider_leaf(pv,name);
   if(leaf){
    const cJSON *hist=jget(leaf,"history");int size=cJSON_GetArraySize(hist);
    for(int i=size-1;i>=0;i--){const cJSON *entry=cJSON_GetArrayItem(hist,i);int v=(int)cc_num(entry,"delay");if(v>0){ms=v;break;}}
    if(ms<=0&&cJSON_IsTrue(jget(leaf,"alive")))ms=-1;
   }
   cJSON_Delete(pv);
   if(ms<0)return reply(0,"该节点尚无检测记录；核心会在下次健康检查后给出连通延迟");
  }
  if(ms>0)cc_prefs_record_delay(name,ms);
  char msg[96];snprintf(msg,sizeof(msg),ms>0?"连通延迟 %d ms":"测速失败或超时",ms);return reply(ms>0,msg);
 }else if(!strcmp(action,"clash.favorite")){
  const char *name=jstr(args,"name");if(!*name||strlen(name)>512)return reply(0,"请选择节点");
  if(!cc_prefs_toggle_favorite(name))return reply(0,"节点偏好保存失败，请重试");
  cJSON *prefs=cc_prefs();int on=cc_prefs_favorite(prefs,name);cJSON_Delete(prefs);
  return reply(1,on?"已加入收藏":"已取消收藏");
 }else if(!strcmp(action,"clash.about")){
  /* Installed version plus the scope that has actually been exercised here.
   * Nothing on this page claims more coverage than the release notes do. */
  cJSON *r=reply(1,"版本与验证范围"),*rep=cJSON_AddObjectToObject(r,"report"),*lines=cJSON_AddArrayToObject(rep,"lines");
  cJSON_AddStringToObject(rep,"title","版本与验证范围");
  char *release=cc_readfile(CC_ROOT "/../u60-panel/portable-release");
  if(release){char *nl=strchr(release,'\n');if(nl)*nl=0;}
  char line[240];
  snprintf(line,sizeof(line),"已安装版本：%s",release&&*release?release:"未知");cJSON_AddItemToArray(lines,cJSON_CreateString(line));
  free(release);
  cJSON *v=cc_get("/version");
  snprintf(line,sizeof(line),"Mihomo 核心：%s",*jstr(v,"version")?jstr(v,"version"):"不可用");cJSON_AddItemToArray(lines,cJSON_CreateString(line));cJSON_Delete(v);
  snprintf(line,sizeof(line),"代理覆盖：IPv4 TCP 与 DNS；UDP 443 拒绝");cJSON_AddItemToArray(lines,cJSON_CreateString(line));
  cJSON_AddItemToArray(lines,cJSON_CreateString("未代理：IPv6 与 443 以外的 UDP"));
  cJSON_AddItemToArray(lines,cJSON_CreateString("已实机验证：增强屏幕、双击电源切换、原厂网页、热点上网、节点选择与回读、订阅节点连通延迟、规则/全局模式切换"));
  cJSON_AddItemToArray(lines,cJSON_CreateString("B31已验证：2.4G上游、停止/恢复中继、热点客户端IPv4 HTTPS与透明代理；不代表所有设备自动通过"));
  cJSON_AddItemToArray(lines,cJSON_CreateString("未验证：B31外接USB网卡、5G上游完整下游验收、冷启动恢复、长待机、完整充放电、长时高负载、第二台设备首装"));
  cJSON_AddItemToArray(lines,cJSON_CreateString("回退：USB ADB 的 restore-boot；升级前的程序备份保留在设备本机"));
  return r;
 }else if(!strcmp(action,"clash.history")){
  /* Read-only history report. Never re-runs anything and never prints request bodies. */
  int fd=-1;cJSON *prefs=cc_prefs_lock(0,&fd),*history=jget(prefs,"history");
  cJSON *r=reply(1,"最近操作"),*rep=cJSON_AddObjectToObject(r,"report"),*lines=cJSON_AddArrayToObject(rep,"lines");
  cJSON_AddStringToObject(rep,"title","最近操作");
  if(!cJSON_GetArraySize(history))cJSON_AddItemToArray(lines,cJSON_CreateString("还没有记录。"));
  cJSON *h;int shown=0;
  cJSON_ArrayForEach(h,history){
   if(shown++>=10)break;
   time_t at=(time_t)cc_num(h,"at");struct tm tm;char when[32]="时间未知";
   if(at>0&&localtime_r(&at,&tm))strftime(when,sizeof(when),"%m-%d %H:%M",&tm);
   char line[260];snprintf(line,sizeof(line),"%s · %s：%s",when,cJSON_IsTrue(jget(h,"ok"))?"成功":"未完成",jstr(h,"message"));
   cJSON_AddItemToArray(lines,cJSON_CreateString(line));
  }
  cc_prefs_unlock(fd);cJSON_Delete(prefs);return r;
 }else if(!strcmp(action,"clash.diagnose")){
  char out[2048],msg[420];char *av[]={"network-profile.sh","verify",NULL};int ran=run_cmd(CC_PROFILE_SCRIPT,av,NULL,out,sizeof(out));
  cJSON *v=ran?cJSON_Parse(out):NULL;
  if(!cJSON_IsObject(v)){cJSON_Delete(v);return reply(0,"覆盖自检脚本不可用，请检查网络协调服务");}
  const char *profile=jstr(v,"profile");cJSON *red=jget(v,"redirect");
  int tcp=cJSON_IsTrue(jget(red,"prerouting_tcp")),dns=cJSON_IsTrue(jget(red,"dns")),reject=cJSON_IsTrue(jget(red,"udp443_reject")),guard=cJSON_IsTrue(jget(red,"guard")),v6=cJSON_IsTrue(jget(v,"ipv6_default_route"));
  if(!strcmp(profile,"clash")){
   if(tcp&&dns)snprintf(msg,sizeof(msg),"已接管 IPv4 TCP 与 DNS%s%s",reject?"；UDP 443 已拒绝":"；UDP 443 未拒绝",v6?"；IPv6 可能绕过":"");
   else snprintf(msg,sizeof(msg),"转发不完整：TCP %s，DNS %s；请重新启用代理",tcp?"已生效":"未生效",dns?"已生效":"未生效");
  }else if(!strcmp(profile,"error"))snprintf(msg,sizeof(msg),"异常状态：转发可能被阻断%s，请检查出口",guard?"（失败保护已生效）":"");
  else snprintf(msg,sizeof(msg),"%s：未接管上网，仅核心运行",!strcmp(profile,"tailscale")?"Tailscale 出口":"当前直连");
  int covered=!strcmp(profile,"clash")&&tcp&&dns;
  cJSON_Delete(v);
  return reply(covered,msg);
 }else if(!strcmp(action,"clash.provider")||!strcmp(action,"clash.rule_provider")){
  const char *name=jstr(args,"name");if(!*name||strlen(name)>512)return reply(0,"订阅名称无效");cc_urlenc(name,enc,sizeof(enc));snprintf(path,sizeof(path),"/providers/%s/%s",!strcmp(action,"clash.provider")?"proxies":"rules",enc);ok=cc_write("PUT",path,NULL);if(ok){j=cc_get(path);ok=j!=NULL;cJSON_Delete(j);}
 }else if(!strcmp(action,"clash.close_connections")){
  ok=cc_write("DELETE","/connections",NULL);
 }else if(!strcmp(action,"clash.flush_dns")){
  ok=cc_write("POST","/cache/dns/flush",NULL);
 }else if(!strcmp(action,"clash.service")){
  const char *op=jstr(args,"operation");if(strcmp(op,"start")&&strcmp(op,"stop"))return reply(0,"操作无效");char *argv[]={"/data/u60-panel/network-profile.sh",!strcmp(op,"start")?"clash-enable":"clash-stop",NULL};char out[4096];ok=run_cmd(argv[0],argv,NULL,out,sizeof(out));cJSON*receipt=cJSON_Parse(out);if(!ok||!cJSON_IsTrue(jget(receipt,"ok"))){if(cJSON_IsObject(receipt)&&cJSON_IsFalse(jget(receipt,"ok"))){cJSON_AddStringToObject(receipt,"message",cJSON_IsTrue(jget(receipt,"fail_closed"))?"服务操作失败，已阻断公网转发；请检查出口":"代理服务操作失败，请检查出口状态");return receipt;}cJSON_Delete(receipt);return reply(0,"代理服务操作失败，请检查出口状态");}cJSON_Delete(receipt);
  j=cc_get("/version");ok=ok&&(!strcmp(op,"start")?j!=NULL:j==NULL);cJSON_Delete(j);
 }else if(!strcmp(action,"clash.rule_add")||!strcmp(action,"clash.rule_edit")){
  cJSON *rules=cc_local_rules();int count=cJSON_GetArraySize(rules),idx=(int)cc_num(args,"index");int edit=!strcmp(action,"clash.rule_edit");const char *op=jstr(args,"operation");
  if(count>=100&&!edit){cJSON_Delete(rules);return reply(0,"最多保存 100 条本地规则");}
  if(edit&&(!cJSON_IsNumber(jget(args,"index"))||idx<0||idx>=count||strcmp(jstr(args,"expected_rule"),jstr(cJSON_GetArrayItem(rules,idx),"rule")))){cJSON_Delete(rules);return reply(0,"规则已变化，请刷新");}
  if(edit&&!strcmp(op,"delete"))cJSON_DeleteItemFromArray(rules,idx);
  else if(edit&&!strcmp(op,"toggle")){j=cJSON_GetArrayItem(rules,idx);int enabled=cJSON_IsTrue(jget(j,"enabled"));cJSON_ReplaceItemInObject(j,"enabled",cJSON_CreateBool(!enabled));}
  else if(edit&&(!strcmp(op,"up")||!strcmp(op,"down"))){int dst=idx+(!strcmp(op,"up")?-1:1);if(dst>=0&&dst<count){j=cJSON_DetachItemFromArray(rules,idx);cJSON_InsertItemInArray(rules,dst,j);}}
  else {
   const char *type=jstr(args,"type"),*pattern=jstr(args,"pattern"),*policy=jstr(args,"policy");
   int is_cidr=!strcmp(type,"IP-CIDR")||!strcmp(type,"IP-CIDR6");
   if((!is_cidr&&strcmp(type,"DOMAIN")&&strcmp(type,"DOMAIN-SUFFIX"))||!cc_safe_token(pattern,240)||!cc_safe_token(policy,160)){cJSON_Delete(rules);return reply(0,"规则格式无效");}
   char line[512];snprintf(line,sizeof(line),is_cidr?"%s,%s,%s,no-resolve":"%s,%s,%s",type,pattern,policy);j=cJSON_CreateObject();cJSON_AddStringToObject(j,"rule",line);cJSON_AddBoolToObject(j,"enabled",edit?cJSON_IsTrue(jget(cJSON_GetArrayItem(rules,idx),"enabled")):1);
   if(edit)cJSON_ReplaceItemInArray(rules,idx,j);else cJSON_AddItemToArray(rules,j);
  }
  ok=cc_save_rules(rules);cJSON_Delete(rules);
 }else return reply(0,"暂不支持该代理操作");
 result=reply(ok,ok?"已应用并检查":"操作未完成，请检查服务状态");return result;
}
/* Every Clash action passes through here so the bounded operation history sees
 * one outcome per request. Messages are recorded, request bodies are not. */
static cJSON *control_clash_action(const char *action,const cJSON *args)
{
 cJSON *r=cc_action_inner(action,args);
 if(r)cc_prefs_record(action,cJSON_IsTrue(jget(r,"ok")),jstr(r,"message"));
 return r;
}
