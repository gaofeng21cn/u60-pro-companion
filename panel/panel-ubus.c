/* Private stdin/stdout UBUS bridge: credentials never enter process arguments.
 * Caller is the root-only panel-control executable; no network listener.
 * Supports both single {"object","method","args"} requests and {"batch":[...]}
 * multi-call pipelines over a single dlopen + ubus socket connection. */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <libubus.h>
#include <libubox/blobmsg_json.h>
#include "cJSON.h"
#include <dlfcn.h>

__typeof__(&ubus_connect) dyn_ubus_connect;
__typeof__(&ubus_lookup_id) dyn_ubus_lookup_id;
__typeof__(&ubus_invoke_fd) dyn_ubus_invoke_fd;
__typeof__(&ubus_free) dyn_ubus_free;
__typeof__(&blob_buf_init) dyn_blob_buf_init;
__typeof__(&blob_buf_free) dyn_blob_buf_free;
__typeof__(&blobmsg_add_json_from_string) dyn_blobmsg_add_json_from_string;
__typeof__(&blobmsg_format_json_with_cb) dyn_blobmsg_format_json_with_cb;

static void wipe_str(char *s) {
 if (!s) return;
 volatile unsigned char *p = (volatile unsigned char *)s;
 size_t n = strlen(s);
 while (n--) *p++ = 0;
}

static int load_api(void){
 const char *libs[]={"/lib/libubox.so.20230523","/lib/libubus.so.20230605","/lib/libblobmsg_json.so.20230523"};
 for(unsigned i=0;i<sizeof(libs)/sizeof(libs[0]);i++)if(!dlopen(libs[i],RTLD_NOW|RTLD_GLOBAL))return 0;
 *(void**)(&dyn_ubus_connect)=dlsym(RTLD_DEFAULT,"ubus_connect");if(!dyn_ubus_connect)return 0;
 *(void**)(&dyn_ubus_lookup_id)=dlsym(RTLD_DEFAULT,"ubus_lookup_id");if(!dyn_ubus_lookup_id)return 0;
 *(void**)(&dyn_ubus_invoke_fd)=dlsym(RTLD_DEFAULT,"ubus_invoke_fd");if(!dyn_ubus_invoke_fd)return 0;
 *(void**)(&dyn_ubus_free)=dlsym(RTLD_DEFAULT,"ubus_free");if(!dyn_ubus_free)return 0;
 *(void**)(&dyn_blob_buf_init)=dlsym(RTLD_DEFAULT,"blob_buf_init");if(!dyn_blob_buf_init)return 0;
 *(void**)(&dyn_blob_buf_free)=dlsym(RTLD_DEFAULT,"blob_buf_free");if(!dyn_blob_buf_free)return 0;
 *(void**)(&dyn_blobmsg_add_json_from_string)=dlsym(RTLD_DEFAULT,"blobmsg_add_json_from_string");if(!dyn_blobmsg_add_json_from_string)return 0;
 *(void**)(&dyn_blobmsg_format_json_with_cb)=dlsym(RTLD_DEFAULT,"blobmsg_format_json_with_cb");if(!dyn_blobmsg_format_json_with_cb)return 0;
 return 1;
}

struct capture_slot {
 char *json;
 int received;
};

static void capture_cb(struct ubus_request *r, int type, struct blob_attr *msg) {
 (void)type;
 if (!msg || !r || !r->priv) return;
 struct capture_slot *slot = (struct capture_slot *)r->priv;
 if (slot->received) return;
 char *json = dyn_blobmsg_format_json_with_cb(msg, true, NULL, NULL, -1);
 if (json) {
  slot->json = json;
  slot->received = 1;
 }
}

static int name_valid(const char *s){
 if(!s||!*s||strlen(s)>120)return 0;
 for(;*s;s++)if(!((*s>='a'&&*s<='z')||(*s>='A'&&*s<='Z')||(*s>='0'&&*s<='9')||strchr("._-",*s)))return 0;
 return 1;
}

struct obj_id_entry {
 char name[124];
 uint32_t id;
 int rc;
};

static int cached_lookup_id(struct ubus_context *ctx, struct obj_id_entry *cache, int *count, int cap, const char *name, uint32_t *out_id) {
 for (int i = 0; i < *count; i++) {
  if (!strcmp(cache[i].name, name)) {
   *out_id = cache[i].id;
   return cache[i].rc;
  }
 }
 uint32_t id = 0;
 int rc = dyn_ubus_lookup_id(ctx, name, &id);
 if (*count < cap) {
  snprintf(cache[*count].name, sizeof(cache[*count].name), "%s", name);
  cache[*count].id = id;
  cache[*count].rc = rc;
  (*count)++;
 }
 *out_id = id;
 return rc;
}

static int invoke_one(struct ubus_context *ctx, struct obj_id_entry *cache, int *cache_n, int cache_cap, const cJSON *item, int timeout_ms, char **out_json) {
 *out_json = NULL;
 const cJSON *o = cJSON_GetObjectItemCaseSensitive(item, "object");
 const cJSON *m = cJSON_GetObjectItemCaseSensitive(item, "method");
 const cJSON *a = cJSON_GetObjectItemCaseSensitive(item, "args");
 if (!cJSON_IsString(o) || !cJSON_IsString(m) || !name_valid(o->valuestring) || !name_valid(m->valuestring) || !cJSON_IsObject(a))
  return 2;
 uint32_t id = 0;
 int rc = cache ? cached_lookup_id(ctx, cache, cache_n, cache_cap, o->valuestring, &id) : dyn_ubus_lookup_id(ctx, o->valuestring, &id);
 struct blob_buf b = {0};
 dyn_blob_buf_init(&b, 0);
 char *json = cJSON_PrintUnformatted(a);
 if (!json || !dyn_blobmsg_add_json_from_string(&b, json)) rc = 2;
 if (json) { wipe_str(json); free(json); }
 struct capture_slot slot = {NULL, 0};
 if (!rc) rc = dyn_ubus_invoke_fd(ctx, id, m->valuestring, b.head, capture_cb, &slot, timeout_ms, -1);
 dyn_blob_buf_free(&b);
 if (rc) {
  if (slot.json) { wipe_str(slot.json); free(slot.json); }
  return 4;
 }
 *out_json = slot.json;
 return 0;
}

int main(void){
 if(!load_api())return 5;
 char input[65536];size_t n=fread(input,1,sizeof(input)-1,stdin);if(!feof(stdin)||!n)return 2;input[n]=0;
 cJSON *req=cJSON_Parse(input);memset(input,0,sizeof(input));if(!req)return 2;
 cJSON *batch=cJSON_GetObjectItemCaseSensitive(req,"batch");
 if(cJSON_IsArray(batch)){
  int count=cJSON_GetArraySize(batch);
  if(count<0||count>64){cJSON_Delete(req);return 2;}
  struct ubus_context *ctx=dyn_ubus_connect(NULL);
  if(!ctx){cJSON_Delete(req);return 3;}
  struct obj_id_entry cache[48];int cache_n=0;
  fputs("{\"ok\":true,\"results\":[",stdout);
  for(int i=0;i<count;i++){
   if(i)fputc(',',stdout);
   char *resp=NULL;
   int rc=invoke_one(ctx,cache,&cache_n,48,cJSON_GetArrayItem(batch,i),2500,&resp);
   if(rc==0){
    fputs("{\"ok\":true,\"data\":",stdout);
    fputs(resp?resp:"{}",stdout);
    fputc('}',stdout);
   }else{
    fputs("{\"ok\":false}",stdout);
   }
   if(resp){wipe_str(resp);free(resp);}
  }
  fputs("]}\n",stdout);fflush(stdout);
  dyn_ubus_free(ctx);cJSON_Delete(req);return 0;
 }
 struct ubus_context *ctx=dyn_ubus_connect(NULL);if(!ctx){cJSON_Delete(req);return 3;}
 char *resp=NULL;
 int rc=invoke_one(ctx,NULL,NULL,0,req,5000,&resp);
 if(!rc){puts(resp?resp:"{}");fflush(stdout);}
 if(resp){wipe_str(resp);free(resp);}
 dyn_ubus_free(ctx);cJSON_Delete(req);return rc;
}
