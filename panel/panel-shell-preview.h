/* Offline fixtures only; include after shell UI. Never invokes actual settings. */
#include <assert.h>
static void shell_preview_fixture(struct app*a){
 memset(a,0,sizeof(*a));a->bat=86;a->temp=38;a->clash_online=1;strcpy(a->operator,"中国电信");strcpy(a->net_type,"5G SA");strcpy(a->ts_state,"已连接");strcpy(a->wifi_on,"1");strcpy(a->usb_mode,"网络共享");
 a->shell.snapshot=cJSON_Parse("{\"ok\":true,\"data\":{\"download_bps\":12792627,\"upload_bps\":1814036,\"today_bytes\":2329282334,\"month_bytes\":72209832263,\"battery\":86,\"temperature\":38,\"clients\":4,\"operator\":\"中国电信\",\"network\":\"5G SA\",\"wifi_status\":\"双频已开启\",\"usb_status\":\"USB 网络共享\",\"clash_status\":\"运行中 · 规则\",\"tailscale_status\":\"已连接\"},\"sections\":[{\"id\":\"wifi\",\"title\":\"Wi-Fi\",\"items\":[{\"label\":\"Wi-Fi 开关\",\"value\":true,\"type\":\"toggle\",\"action\":\"wifi.toggle\",\"args\":{\"enabled\":false}},{\"label\":\"无线名称与密码\",\"value\":\"U60-PRO\",\"type\":\"form\",\"action\":\"wifi.settings\",\"fields\":[{\"key\":\"ssid\",\"label\":\"网络名称\",\"value\":\"U60-PRO\",\"required\":true},{\"key\":\"password\",\"label\":\"Wi-Fi 密码\",\"kind\":\"password\",\"value\":\"preview-only\"},{\"key\":\"band\",\"label\":\"频段\",\"kind\":\"choice\",\"value\":\"5g\",\"choices\":[{\"label\":\"2.4 GHz\",\"value\":\"2g\"},{\"label\":\"5 GHz\",\"value\":\"5g\"}]}]},{\"label\":\"MLO\",\"value\":\"未提供\",\"type\":\"toggle\",\"enabled\":false,\"reason\":\"设备尚未提供可靠的开关状态，因此暂不能修改。\"}]},{\"id\":\"clash\",\"title\":\"Clash\",\"items\":[{\"label\":\"代理服务\",\"value\":\"运行中\",\"type\":\"info\"},{\"label\":\"工作模式\",\"value\":\"规则\",\"type\":\"choice\",\"action\":\"clash.mode\",\"choices\":[{\"label\":\"规则\",\"args\":{\"mode\":\"rule\"}},{\"label\":\"全局\",\"args\":{\"mode\":\"global\"}},{\"label\":\"直连\",\"args\":{\"mode\":\"direct\"}}]},{\"label\":\"默认代理\",\"value\":\"香港 · 优选 01\",\"type\":\"choice\",\"action\":\"clash.select\",\"choices\":[{\"label\":\"香港 · 优选 01\",\"args\":{\"name\":\"香港 · 优选 01\"}},{\"label\":\"日本 · 东京 02\",\"args\":{\"name\":\"日本 · 东京 02\"}}]},{\"label\":\"订阅剩余额度\",\"value\":\"168.4 / 200 GB\",\"type\":\"info\"},{\"label\":\"当前连接\",\"value\":\"18 个\",\"type\":\"info\"}]},{\"id\":\"tailscale\",\"title\":\"Tailscale\",\"items\":[{\"label\":\"组网状态\",\"value\":\"已连接\",\"type\":\"info\"},{\"label\":\"设备地址\",\"value\":\"100.64.0.2\",\"type\":\"info\"},{\"label\":\"断开组网\",\"type\":\"action\",\"action\":\"tailscale.down\",\"confirm\":true}]}]}");
 assert(a->shell.snapshot);
 cJSON_AddItemToArray(sh_get(a->shell.snapshot,"sections"),cJSON_Parse("{\"id\":\"cell\",\"title\":\"蜂窝网络\",\"items\":[{\"id\":\"signal\",\"label\":\"信号格数\",\"type\":\"info\",\"value\":\"5\"}]}"));
 cJSON_AddItemToArray(sh_get(a->shell.snapshot,"sections"),cJSON_Parse("{\"id\":\"network-control\",\"title\":\"终端网络\",\"items\":[{\"id\":\"network-status\",\"label\":\"网络能力\",\"type\":\"info\",\"value\":\"网页查看状态与启停\"},{\"id\":\"network-clients\",\"label\":\"连接设备\",\"type\":\"info\",\"value\":\"网页按 MAC 管理\"}]}"));
 cJSON*d=sh_get(a->shell.snapshot,"data");cJSON_AddNumberToObject(d,"cpu_percent",12.123456);cJSON_AddNumberToObject(d,"memory_percent",48.345678);cJSON_AddStringToObject(d,"network_profile","clash");cJSON_AddNumberToObject(d,"uptime_seconds",13320);cJSON_AddStringToObject(d,"clock_text","14:32");cJSON_AddStringToObject(d,"signal","-83 dBm");cJSON_AddStringToObject(d,"band","n78");cJSON_AddStringToObject(d,"physical_iface","蜂窝");cJSON_AddItemToObject(d,"clash",cJSON_Parse("{\"online\":true,\"mode\":\"rule\",\"node\":\"香港 · 优选 01\",\"upload\":127534254,\"download\":2132353321,\"quota_remaining\":180818123161,\"connections\":18}"));
 cJSON_ReplaceItemInObject(d,"band",cJSON_CreateString("n78 · 20 MHz"));cJSON_AddStringToObject(d,"signal_detail","-94 dBm · SINR 23");
 cJSON*usage=cJSON_AddObjectToObject(d,"usage");cJSON_AddBoolToObject(usage,"available",1);cJSON_AddBoolToObject(usage,"persisted",1);cJSON_AddBoolToObject(usage,"stored_ledger_exists",1);cJSON_AddNumberToObject(usage,"used_bytes",72209832263.0);cJSON_AddStringToObject(usage,"warning","normal");
 a->rate_history_count=32;static const double rates[]={.22,.36,.31,.48,.45,.63,.52,.81,.72,.55,.67,.93,.76,.65,.88,.72,.57,.44,.61,.74,.53,.69,.85,.62,.51,.46,.64,.81,.73,.54,.77,.68};for(int i=0;i<32;i++)a->rate_history[i]=rates[i];
 cJSON_AddItemToObject(d,"auth_bypass",cJSON_Parse("{\"available\":true,\"enabled\":true,\"guard_running\":true,\"drift\":false,\"valid\":0,\"switch\":0}"));
}
static void shell_preview_hits(struct app*a){int i,j;for(i=0;i<a->nhits;i++){assert(a->hits[i].id!=SH_REFRESH && a->hits[i].id!=SH_FIELD_PREV && a->hits[i].id!=SH_FIELD_NEXT);assert(a->hits[i].x0>=0&&a->hits[i].y0>=0&&a->hits[i].x1<=320&&a->hits[i].y1<=480);for(j=0;j<i;j++){int overlap=a->hits[i].x0<a->hits[j].x1&&a->hits[i].x1>a->hits[j].x0&&a->hits[i].y0<a->hits[j].y1&&a->hits[i].y1>a->hits[j].y0;if(overlap)fprintf(stderr,"overlap: [%d] id=%d (%d,%d,%d,%d) [%d] id=%d (%d,%d,%d,%d)\n",j,a->hits[j].id,a->hits[j].x0,a->hits[j].y0,a->hits[j].x1,a->hits[j].y1,i,a->hits[i].id,a->hits[i].x0,a->hits[i].y0,a->hits[i].x1,a->hits[i].y1);assert(!overlap);}}}
static void shell_preview_write(struct drm_buf*b,const char*dir,int page){char path[1024];int i;snprintf(path,sizeof(path),"%s/shell-%02d.ppm",dir,page);FILE*f=fopen(path,"wb");assert(f);fprintf(f,"P6\n320 480\n255\n");for(i=0;i<320*480;i++){uint16_t p=b->map[i];unsigned char rgb[]={((p>>11)&31)*255/31,((p>>5)&63)*255/63,(p&31)*255/31};fwrite(rgb,1,3,f);}fclose(f);}
static cJSON *shell_preview_large_choices(struct app*a){
 cJSON*it=cJSON_CreateObject();cJSON_AddStringToObject(it,"label","全部代理节点");cJSON_AddStringToObject(it,"type","choice");cJSON_AddStringToObject(it,"action","preview.select");cJSON_AddBoolToObject(it,"confirm",1);
 cJSON*base=cJSON_AddObjectToObject(it,"args");cJSON_AddStringToObject(base,"group","策略甲");cJSON_AddStringToObject(base,"name","must-be-overridden");cJSON*choices=cJSON_AddArrayToObject(it,"choices");
 const char*regions[]={"香港","日本","美国","德国"};
 for(int i=0;i<96;i++){char label[100],value[40];snprintf(label,sizeof(label),"%s · 节点 %03d",regions[i%4],i);if(i==95)snprintf(label,sizeof(label),"SPECIAL Test 095");snprintf(value,sizeof(value),"node-id-%03d",i);cJSON*c=cJSON_CreateObject();cJSON_AddStringToObject(c,"label",label);cJSON_AddStringToObject(c,"value",value);cJSON*args=cJSON_AddObjectToObject(c,"args");cJSON_AddStringToObject(args,"name",label);cJSON_AddNumberToObject(args,"index",i);cJSON_AddItemToArray(choices,c);}
 cJSON_AddItemToArray(sh_get(sh_section(a,"clash"),"items"),it);return it;
}
static void shell_preview_type_search(struct app*a,const char*query){
 shell_hit(a,SH_SEARCH);assert(a->shell.editor==2);shell_hit(a,SH_SEARCH_CLEAR);
 for(const char*p=query;*p;p++){if(*p==' '){shell_hit(a,SH_SPACE);continue;}int page=(*p>='0'&&*p<='9')?1:0;while(a->shell.key_page!=page)shell_hit(a,SH_KEYMODE);char c=*p;if(c>='A'&&c<='Z'){if(!a->shell.shift)shell_hit(a,SH_SHIFT);c+=32;}else if(a->shell.shift)shell_hit(a,SH_SHIFT);const char*k=strchr(sh_keyboard(&a->shell),c);assert(k);shell_hit(a,SH_KEY+(int)(k-sh_keyboard(&a->shell)));}
 assert(!strcmp(a->shell.search_edit,query));shell_hit(a,SH_DONE);assert(a->shell.editor==0&&a->shell.choice_page==0);
}
static void shell_preview_search_tests(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);a.shell.tab=2;sh_open_section(&a,"clash");cJSON*original=shell_preview_large_choices(&a);char*before=cJSON_PrintUnformatted(original);
 sh_open_item(&a,original);assert(sh_choice_count(&a.shell)==96);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,15);
 shell_hit(&a,SH_SEARCH);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,16);shell_hit(&a,SH_CANCEL);assert(sh_choice_count(&a.shell)==96);
 shell_preview_type_search(&a,"HK");assert(sh_choice_count(&a.shell)==24);assert(sh_num(sh_get(sh_choice_at(&a.shell,1),"args"),"index",-1)==4);
 a.shell.choice_page=504;assert(a.shell.choice_page==504);shell_hit(&a,SH_SEARCH);snprintf(a.shell.search_edit,sizeof(a.shell.search_edit),"jp");shell_hit(&a,SH_CANCEL);assert(!strcmp(a.shell.choice_search,"HK")&&a.shell.choice_page==504&&sh_choice_count(&a.shell)==24);
 a.shell.choice_page=252;shell_render(b,&a);assert(a.shell.choice_page==252);a.shell.choice_page=504;shell_render(b,&a);assert(a.shell.choice_page==504);
 /* Refresh can reorder or replace every live option without changing the
  * open cloned choice payload or the active filtered row mapping. */
 shell_hit(&a,SH_REFRESH);assert(!strcmp(a.shell.choice_search,"HK")&&a.shell.choice_page==504);
 cJSON*live=cJSON_GetArrayItem(sh_get(original,"choices"),0);cJSON_ReplaceItemInObject(live,"label",cJSON_CreateString("REFRESHED ONLY"));assert(sh_choice_count(&a.shell)==24);
 shell_preview_type_search(&a,"hk 04");assert(sh_choice_count(&a.shell)==4);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,17);
 cJSON_Delete(a.shell.snapshot);a.shell.snapshot=cJSON_CreateObject();assert(sh_choice_count(&a.shell)==4);
 shell_hit(&a,SH_CHOICE+2);assert(a.shell.modal==2);assert(sh_num(a.shell.pending_args,"index",-1)==44);assert(!strcmp(sh_str(a.shell.pending_args,"group",""),"策略甲"));assert(!strcmp(sh_str(a.shell.pending_args,"name",""),"香港 · 节点 044"));assert(!strcmp(sh_str(a.shell.draft,"action",""),"preview.select"));shell_hit(&a,SH_CANCEL);assert(!a.shell.draft&&!a.shell.choice_search[0]);cJSON_Delete(a.shell.snapshot);
 /* Reopening/cancelling filtering never changes the original option array. */
 shell_preview_fixture(&a);original=shell_preview_large_choices(&a);char*restored=cJSON_PrintUnformatted(original);assert(!strcmp(before,restored));free(restored);
 sh_open_item(&a,original);shell_preview_type_search(&a,"special");assert(sh_choice_count(&a.shell)==1);assert(sh_num(sh_get(sh_choice_at(&a.shell,0),"args"),"index",-1)==95);
 shell_preview_type_search(&a,"087");assert(sh_choice_count(&a.shell)==1);assert(sh_num(sh_get(sh_choice_at(&a.shell,0),"args"),"index",-1)==87);
 shell_preview_type_search(&a,"zzzz");assert(sh_choice_count(&a.shell)==0);shell_hit(&a,SH_CHOICE);assert(a.shell.modal==1&&!a.shell.pending_args);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,18);
 shell_hit(&a,SH_SEARCH_CLEAR);assert(sh_choice_count(&a.shell)==96&&a.shell.choice_page==0);shell_hit(&a,SH_SEARCH);memset(a.shell.search_edit,'x',SHELL_SEARCH_CAP-1);a.shell.search_edit[SHELL_SEARCH_CAP-1]=0;shell_hit(&a,SH_KEY);assert(strlen(a.shell.search_edit)==SHELL_SEARCH_CAP-1);shell_hit(&a,SH_CANCEL);assert(!a.shell.choice_search[0]);shell_hit(&a,SH_CANCEL);
 restored=cJSON_PrintUnformatted(original);assert(!strcmp(before,restored));free(restored);free(before);
 /* Large field choices use the same stable mapping without modifying args
  * belonging to a different field or the parent form. */
 cJSON*form=cJSON_CreateObject();cJSON_AddStringToObject(form,"type","form");cJSON_AddStringToObject(form,"label","策略选项");cJSON_AddStringToObject(form,"action","preview.form");cJSON*fs=cJSON_AddArrayToObject(form,"fields"),*field=cJSON_CreateObject();cJSON_AddStringToObject(field,"key","policy");cJSON_AddStringToObject(field,"label","策略名称");cJSON_AddStringToObject(field,"kind","choice");cJSON_AddStringToObject(field,"value","untouched");cJSON_AddItemToObject(field,"choices",cJSON_Duplicate(sh_get(original,"choices"),1));cJSON_AddItemToArray(fs,field);
 sh_open_item(&a,form);cJSON_Delete(form);shell_hit(&a,SH_FIELD);shell_preview_type_search(&a,"JP");assert(sh_choice_count(&a.shell)==24);a.shell.choice_page=252;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,19);shell_hit(&a,SH_CANCEL);assert(a.shell.modal==4&&!strcmp(a.shell.values[0],"untouched"));shell_hit(&a,SH_FIELD);assert(!a.shell.choice_search[0]&&sh_choice_count(&a.shell)==96);shell_preview_type_search(&a,"JP");a.shell.choice_page=252;shell_render(b,&a);shell_hit(&a,SH_CHOICE+6);assert(a.shell.modal==4&&!strcmp(a.shell.values[0],"node-id-025"));assert(!a.shell.choice_search[0]);sh_close(&a);cJSON_Delete(a.shell.snapshot);
}
static int shell_preview_same_region_off(struct drm_buf*b,const uint16_t*before,int y_off,int x0,int y0,int x1,int y1){
 for(int y=y0;y<y1;y++)for(int x=x0;x<x1;x++)if(b->map[y*320+x]!=before[(y-y_off)*320+x])return 0;return 1;
}
static int shell_preview_same_region(struct drm_buf*b,const uint16_t*before,int x0,int y0,int x1,int y1){
 return shell_preview_same_region_off(b,before,0,x0,y0,x1,y1);
}
static void shell_preview_statusbar(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);cJSON*d=sh_get(a.shell.snapshot,"data"),*signal=cJSON_GetArrayItem(sh_get(sh_section(&a,"cell"),"items"),0);
 const char*bad[]={"", "—", "-83", "-83 dBm", "6", "5 bars", "4.5", "999999999999999999999999999"};
 for(size_t i=0;i<sizeof(bad)/sizeof(bad[0]);i++){cJSON*v=cJSON_CreateString(bad[i]);assert(sh_status_value(v,5)==-1);cJSON_Delete(v);}
 for(int value=0;value<=5;value++){char text[8];snprintf(text,sizeof(text),"%d",value);cJSON_ReplaceItemInObject(signal,"value",cJSON_CreateString(text));assert(sh_signal_bars(&a)==value);}
 /* data.signal is a negative RSRP while the raw cell signalbar stays 5. */
 assert(sh_signal_bars(&a)==5);cJSON_ReplaceItemInObject(signal,"value",cJSON_CreateNull());assert(sh_signal_bars(&a)==-1);
 cJSON_DeleteItemFromObject(signal,"id");assert(sh_signal_bars(&a)==-1);cJSON_ReplaceItemInObject(d,"signal",cJSON_CreateNumber(3));assert(sh_signal_bars(&a)==3);
 cJSON_ReplaceItemInObject(d,"signal",cJSON_CreateNumber(-83));assert(sh_signal_bars(&a)==-1);cJSON_AddStringToObject(signal,"id","signal");cJSON_ReplaceItemInObject(signal,"value",cJSON_CreateString("5"));
 cJSON*invalid_number=cJSON_CreateNumber(3.5);assert(sh_status_value(invalid_number,5)==-1);cJSON_Delete(invalid_number);
 struct tm local={.tm_year=126,.tm_mon=8,.tm_mday=20,.tm_hour=9,.tm_min=59,.tm_sec=0,.tm_isdst=-1};time_t at=mktime(&local);uint16_t before[320*480];
 shell_render(b,&a);sh_statusbar(b,&a,at);memcpy(before,b->map,sizeof(before));sh_statusbar(b,&a,at+59);assert(shell_preview_same_region(b,before,0,0,320,480));
 sh_statusbar(b,&a,at+60);assert(shell_preview_same_region(b,before,0,0,144,480));assert(shell_preview_same_region(b,before,198,0,320,480));assert(shell_preview_same_region(b,before,168,0,174,44));
 for(int n=0;n<=9;n++){char digit[]={(char)('0'+n),0};assert(text_width(digit,22)<=12);}assert(text_width(":",22)<=6&&text_width("100",14)<=28);
 /* Every regular tab and a long section title keep the status region intact. */
 shell_render(b,&a);time_t header_minute=time(NULL)/60;memcpy(before,b->map,sizeof(before));
 for(int tab=0;tab<5;tab++){a.shell.tab=tab;a.shell.subpage=0;shell_render(b,&a);shell_preview_hits(&a);assert(shell_preview_same_region(b,before,198,0,320,44));if(time(NULL)/60==header_minute)assert(shell_preview_same_region(b,before,144,0,198,44));for(int i=0;i<a.nhits;i++)if(a.hits[i].y0<44)assert(a.hits[i].x1<=140);}
 cJSON_ReplaceItemInObject(sh_section(&a,"cell"),"title",cJSON_CreateString("蜂窝网络与高级配置超长标题"));a.shell.tab=1;sh_open_section(&a,"cell");shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,80);
 cJSON*choice=shell_preview_large_choices(&a);cJSON_ReplaceItemInObject(choice,"label",cJSON_CreateString("全部代理节点与超长策略组名称"));sh_open_item(&a,choice);shell_render(b,&a);shell_preview_hits(&a);assert(shell_preview_same_region(b,before,198,0,320,44));if(time(NULL)/60==header_minute)assert(shell_preview_same_region(b,before,144,0,198,44));shell_preview_write(b,dir,81);
 /* Choice return has no hit over the clock, battery or former refresh area. */
 for(int i=0;i<a.nhits;i++)if(a.hits[i].y0<44)assert(a.hits[i].x1<=140);sh_close(&a);a.shell.tab=0;a.shell.subpage=0;
 const int battery_values[]={-1,0,1,15,86,100,101};
 for(int i=0;i<7;i++){cJSON_ReplaceItemInObject(d,"battery",battery_values[i]<0?cJSON_CreateNull():cJSON_CreateNumber(battery_values[i]));cJSON_ReplaceItemInObject(signal,"value",i==0||i==6?cJSON_CreateNull():cJSON_CreateNumber(i==1?0:i==2?1:i==3?2:5));shell_render(b,&a);shell_preview_hits(&a);sh_statusbar(b,&a,at);
  int lit=0;for(int y=14;y<30;y++)for(int x=282;x<305;x++)if(b->map[y*320+x]==SH_CYAN)lit++;assert(lit==(i==0||i==1||i==6?0:i==2?12:i==3?33:150));
  for(int y=0;y<44;y++)for(int x=274;x<282;x++)assert(b->map[y*320+x]==(sh_theme==2?sh_glass_bg[y*320+x]:SH_BG));
  shell_preview_write(b,dir,82+i);
 }
 cJSON_ReplaceItemInObject(d,"battery",cJSON_CreateString("100"));assert(sh_status_value(sh_get(d,"battery"),100)==100);shell_render(b,&a);memcpy(before,b->map,sizeof(before));cJSON_ReplaceItemInObject(d,"battery",cJSON_CreateNumber(100));shell_render(b,&a);assert(shell_preview_same_region(b,before,200,0,284,44));
 sh_close(&a);cJSON_Delete(a.shell.snapshot);puts("PASS: fixed HH:MM cells, all tab/choice headers, no refresh hits, raw signalbar/RSRP distinction, unknown/zero/full battery and signal states");
}
static void shell_preview_usb_badge(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);cJSON*d=sh_get(a.shell.snapshot,"data");
 cJSON*usb=cJSON_AddObjectToObject(d,"usb");cJSON_AddStringToObject(usb,"badge","");
 uint16_t before[320*480];time_t now=time(NULL);const char*values[]={"WAN","LAN","WAIT","ERROR",""};
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++){
  sh_theme=theme;shell_render(b,&a);sh_statusbar(b,&a,now);memcpy(before,b->map,sizeof(before));
  for(int n=0;n<5;n++){
   cJSON_ReplaceItemInObject(usb,"badge",cJSON_CreateString(values[n]));sh_statusbar(b,&a,now);
   assert(shell_preview_same_region(b,before,0,0,199,480));assert(shell_preview_same_region(b,before,230,0,320,480));
   if(n<4)assert(!shell_preview_same_region(b,before,199,0,230,44));
   shell_preview_write(b,dir,110+theme*5+n);
  }
 }
 sh_theme=0;cJSON_Delete(a.shell.snapshot);puts("PASS: USB WAN/LAN/wait/error badge confined left of battery in all themes");
}
static void shell_preview_battery_power(struct drm_buf*b,const char*dir){
 assert(battery_power_effective("Charging","sink",1,1)==BP_INPUT_IDLE);
 assert(battery_power_effective("Full","sink",1,1)==BP_INPUT_IDLE);
 assert(battery_power_effective("Charging","sink",1,0)==BP_CHARGING);
 assert(battery_power_effective("Discharging","source",1,1)==BP_OUTPUT);

 struct app a;shell_preview_fixture(&a);uint16_t before[320*480];time_t now=time(NULL);
 shell_render(b,&a);sh_statusbar(b,&a,now);memcpy(before,b->map,sizeof(before));
 const char*status[]={"Charging","Discharging","Not charging","Full","Discharging","Charging","unknown","Charging","Full"};
 const char*roles[]={"source [sink]","[source] sink","sink","sink","source","source","sink","sink","sink"};
 const int attached[]={1,1,1,1,0,1,1,0,-1};
 const enum panel_battery_power expected[]={BP_CHARGING,BP_OUTPUT,BP_INPUT_IDLE,BP_FULL,BP_BATTERY,BP_UNKNOWN,BP_UNKNOWN,BP_UNKNOWN,BP_UNKNOWN};
 for(int i=0;i<9;i++){
  a.battery_power=battery_power_state(status[i],roles[i],attached[i]);assert(a.battery_power==expected[i]);
  sh_statusbar(b,&a,now);assert(shell_preview_same_region(b,before,0,0,238,480));assert(shell_preview_same_region(b,before,272,0,320,480));
  if(i<2)assert(!shell_preview_same_region(b,before,239,16,271,28));
  else assert(shell_preview_same_region(b,before,238,0,272,44));
  for(int y=0;y<44;y++)for(int x=230;x<238;x++)assert(b->map[y*320+x]==(sh_theme==2?sh_glass_bg[y*320+x]:SH_BG));
  if(i<4)shell_preview_write(b,dir,89+i);
 }
 /* Snapshot refreshes cannot replace local power telemetry. */
 /* Worst-case 100 plus a direction mark must stay inside the fixed body.
  * Compare outside the body across capacity/theme/direction changes. */
 const int capacities[]={0,1,86,100};
 cJSON*d=sh_get(a.shell.snapshot,"data");cJSON*usb=cJSON_AddObjectToObject(d,"usb");cJSON_AddStringToObject(usb,"badge","WAN");
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++)for(int value=0;value<4;value++)for(int state=0;state<3;state++){
  sh_theme=theme;a.battery_power=state==0?BP_CHARGING:state==1?BP_OUTPUT:BP_BATTERY;
  cJSON_ReplaceItemInObject(d,"battery",cJSON_CreateNumber(capacities[value]));
  char digits[8];snprintf(digits,sizeof(digits),"%d",capacities[value]);assert(text_width(digits,14)+7<=30);
  shell_render(b,&a);sh_statusbar(b,&a,now);
  for(int y=0;y<44;y++)for(int x=230;x<238;x++)assert(b->map[y*320+x]==(sh_theme==2?sh_glass_bg[y*320+x]:SH_BG));
  for(int y=0;y<44;y++)for(int x=274;x<282;x++)assert(b->map[y*320+x]==(sh_theme==2?sh_glass_bg[y*320+x]:SH_BG));
  shell_preview_write(b,dir,130+theme*12+value*3+state);
 }
 sh_theme=0;
 a.battery_power=BP_CHARGING;cJSON_Delete(a.shell.snapshot);a.shell.snapshot=cJSON_CreateObject();sh_statusbar(b,&a,now);assert(a.battery_power==BP_CHARGING);
 cJSON_Delete(a.shell.snapshot);puts("PASS: green battery with internal number, centered internal charging plus/output minus, neutral input-idle/full/unplugged/unknown/conflicting states, fixed clock and signal, snapshot independence");
}
static void shell_preview_live_regressions(struct drm_buf*b){
 struct app a;shell_preview_fixture(&a);cJSON*d=sh_get(a.shell.snapshot,"data"),*cl=sh_get(d,"clash");
 /* These regions describe the classic home hierarchy. Beacon has its own
  * layout and is checked separately below. */
 sh_theme=0;
 cJSON_DeleteItemFromObject(d,"clash_status");cJSON_ReplaceItemInObject(cl,"online",cJSON_CreateBool(1));
 a.clash_online=1;shell_render(b,&a);uint16_t before[320*480];memcpy(before,b->map,sizeof(before));
 a.clash_online=0;shell_render(b,&a);int clash_ok=shell_preview_same_region(b,before,12,70,308,94);
 memcpy(before,b->map,sizeof(before));cJSON_DeleteItemFromObject(d,"clock_text");shell_render(b,&a);
 int clock_ok=shell_preview_same_region(b,before,151,0,264,40);
 fprintf(stderr,"Live snapshot regression: Clash=%s clock=%s\n",clash_ok?"PASS":"FAIL",clock_ok?"PASS":"FAIL");
 assert(clash_ok&&clock_ok);
 /* The verified routing verdict, not core-online or legacy text, owns outlet. */
 a.clash_online=1;cJSON_AddStringToObject(d,"clash_status","运行中");cJSON_ReplaceItemInObject(cl,"online",cJSON_CreateBool(1));shell_render(b,&a);memcpy(before,b->map,sizeof(before));cJSON_AddStringToObject(cl,"verdict","direct");shell_render(b,&a);
 assert(!shell_preview_same_region(b,before,12,70,308,94));
 cJSON_DeleteItemFromObject(cl,"verdict");assert(!strcmp(sh_outlet(d),"代理未核验"));
 cJSON*auth=sh_get(d,"auth_bypass");memcpy(before,b->map,sizeof(before));cJSON_ReplaceItemInObject(auth,"guard_running",cJSON_CreateBool(0));shell_render(b,&a);assert(!shell_preview_same_region(b,before,190,70,308,94));cJSON_ReplaceItemInObject(auth,"guard_running",cJSON_CreateBool(1));assert(!strcmp(sh_auth_bypass_label(d),"终端默认放行"));
 char clock_buf[16];sh_clock_text(0,clock_buf,sizeof(clock_buf));assert(!strcmp(clock_buf,"--:--"));
 assert(text_width("100",14)<=28&&text_width("23:59",22)<=58);
 cJSON*usage=sh_get(d,"usage");cJSON_ReplaceItemInObject(usage,"warning",cJSON_CreateString("normal"));shell_render(b,&a);memcpy(before,b->map,sizeof(before));cJSON_ReplaceItemInObject(usage,"warning",cJSON_CreateString("threshold"));shell_render(b,&a);assert(!shell_preview_same_region(b,before,170,184,305,201));
 /* Unknown SIM sampling cannot display an old cycle as current usage. The
  * snapshot also distinguishes an existing file from this sample being saved. */
 cJSON_ReplaceItemInObject(usage,"available",cJSON_CreateBool(1));cJSON_ReplaceItemInObject(usage,"persisted",cJSON_CreateBool(0));cJSON_ReplaceItemInObject(usage,"stored_ledger_exists",cJSON_CreateBool(1));cJSON_ReplaceItemInObject(usage,"used_bytes",cJSON_CreateNumber(1500000000));assert(!strcmp(sh_usage_saved(usage),"已有存档 · 本次估算"));shell_render(b,&a);memcpy(before,b->map,sizeof(before));
 cJSON_ReplaceItemInObject(usage,"available",cJSON_CreateBool(0));assert(!strcmp(sh_usage_saved(usage),"读数未知 · 存档保留"));shell_render(b,&a);assert(!shell_preview_same_region(b,before,170,206,305,229));
 cJSON_ReplaceItemInObject(usage,"available",cJSON_CreateBool(1));cJSON_ReplaceItemInObject(usage,"persisted",cJSON_CreateBool(1));assert(!strcmp(sh_usage_saved(usage),"本次已保存"));
 sh_close(&a);cJSON_Delete(a.shell.snapshot);
}
static void shell_preview_beacon(struct drm_buf*b,const char*dir,int theme,int base){
 struct app a;shell_preview_fixture(&a);sh_theme=theme;
 a.shell.locked=1;shell_render(b,&a);shell_preview_hits(&a);
 assert(a.nhits==1&&a.hits[0].id==SH_UNLOCK);
 assert(a.hits[0].x0==0&&a.hits[0].y0==0&&a.hits[0].x1==320&&a.hits[0].y1==480);
 shell_preview_write(b,dir,base);
 shell_hit(&a,SH_UNLOCK);assert(!a.shell.locked);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+1);
 /* The reported header/card collision must leave a visible blank band. */
 for(int y=68;y<78;y++)for(int x=16;x<304;x++)assert(b->map[y*320+x]==SH_BG);
 for(int i=0;i<a.nhits;i++)assert(a.hits[i].y1-a.hits[i].y0>=44);
 a.shell.tab=4;a.shell.subpage=0;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+2);
 int section_hit=0;for(int i=0;i<a.nhits;i++)if(a.hits[i].id>=SH_SECTION&&a.hits[i].id<SH_SECTION+30)section_hit=1;assert(section_hit);
 /* Supply a representative settings section so the detail screenshot shows
   * real controls rather than the initial loading state. */
 cJSON_AddItemToArray(sh_get(a.shell.snapshot,"sections"),cJSON_Parse("{\"id\":\"system\",\"title\":\"电源与屏幕\",\"items\":[{\"id\":\"theme\",\"label\":\"界面主题\",\"value\":\"深色\",\"type\":\"choice\",\"action\":\"screen.theme\",\"enabled\":true,\"choices\":[{\"label\":\"深色\",\"args\":{\"theme\":\"beacon\"}}]},{\"id\":\"brightness\",\"label\":\"屏幕亮度\",\"value\":\"中\",\"type\":\"choice\",\"action\":\"screen.brightness\",\"enabled\":true,\"choices\":[{\"label\":\"中\",\"args\":{\"value\":160}}]},{\"id\":\"blank\",\"label\":\"自动熄屏\",\"value\":\"2 分钟\",\"type\":\"choice\",\"action\":\"screen.blank\",\"enabled\":true,\"choices\":[{\"label\":\"2 分钟\",\"args\":{\"seconds\":120}}]},{\"id\":\"system.saver\",\"label\":\"原厂节能开关\",\"value\":\"已关闭\",\"type\":\"toggle\",\"action\":\"system.saver\",\"enabled\":true,\"args\":{\"enabled\":true}}]}"));
 cJSON*system_items=sh_get(sh_section(&a,"system"),"items");cJSON_ReplaceItemInArray(system_items,0,panel_theme_item(theme));
 shell_hit(&a,SH_SECTION);assert(!strcmp(a.shell.section,"system")&&a.shell.subpage);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+3);
 shell_hit(&a,SH_BACK);assert(!a.shell.subpage);
 a.shell.tab=1;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+4);
 a.shell.tab=2;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+5);
 a.shell.subpage=0;a.shell.tab=3;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+6);
 a.shell.tab=1;sh_open_section(&a,"wifi");shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+7);
 /* Keep absent telemetry visibly unknown in the redesigned home/lock. */
 cJSON*d=sh_get(a.shell.snapshot,"data");cJSON_DeleteItemFromObject(d,"download_bps");cJSON_DeleteItemFromObject(d,"upload_bps");
 cJSON_DeleteItemFromObject(d,"network");cJSON_DeleteItemFromObject(d,"band");cJSON_DeleteItemFromObject(d,"memory_percent");
 cJSON_ReplaceItemInObject(sh_get(d,"usage"),"available",cJSON_CreateBool(0));
 a.shell.subpage=0;a.shell.tab=0;a.rate_history_count=0;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+8);
 a.shell.locked=1;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,base+9);
 sh_theme=0;cJSON_Delete(a.shell.snapshot);
 puts("PASS: stock dark lock, five tabs and details at 320x480; header clearance; unknown telemetry; targets >=44px");
}
static void shell_preview_motion(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);sh_theme=3;
 static struct panel_motion motion;
 shell_render(b,&a);shell_preview_write(b,dir,530);panel_motion_capture_buf(motion.from,b);
 /* Press feedback must precede any action, then disappear when a drag cancels
  * the tap. It must not change the surrounding header or navigation. */
 assert(shell_pointer(&a,60,130,1,0));assert(!a.shell.subpage&&!a.shell.busy);
 shell_render(b,&a);shell_preview_write(b,dir,531);
 assert(!shell_preview_same_region_off(b,motion.from,PANEL_MOTION_TOP,16,80,304,204));
 assert(shell_preview_same_region_off(b,motion.from,PANEL_MOTION_TOP,0,44,320,80));
 assert(shell_pointer(&a,80,130,1,0));shell_render(b,&a);
 assert(shell_preview_same_region_off(b,motion.from,PANEL_MOTION_TOP,0,44,320,432));
 shell_pointer(&a,80,130,0,1);assert(!a.shell.subpage&&!a.shell.busy);
 shell_pointer(&a,60,130,1,0);shell_pointer(&a,60,130,0,1);
 assert(a.shell.subpage&&!strcmp(a.shell.section,"cell"));
 a.shell.subpage=0;a.shell.section[0]=0;a.shell.tab=4;
 shell_render(b,&a);panel_motion_capture_buf(motion.to,b);
 uint16_t chrome_ref[W*H];memcpy(chrome_ref,b->map,sizeof(chrome_ref));
 motion.direction=1;motion.axis=0;
 for(int frame=0;frame<=10;frame++){
  panel_motion_compose(&motion,b,frame*PANEL_MOTION_MS/10);
  assert(shell_preview_same_region(b,chrome_ref,0,0,320,44));
  assert(shell_preview_same_region(b,chrome_ref,0,432,320,480));
  if(!frame)assert(shell_preview_same_region_off(b,motion.from,PANEL_MOTION_TOP,0,44,320,432));
  if(frame==10)assert(shell_preview_same_region(b,chrome_ref,0,0,320,480));
  shell_preview_write(b,dir,520+frame);
 }
 /* Both directions and both axes obey the real framebuffer pitch and do not
  * touch row padding or fixed top/bottom chrome; only page content moves. */
 static uint16_t padded[H*(W+4)];struct drm_buf pb={.map=padded,.pitch=(W+4)*2};
 for(int axis=0;axis<2;axis++)for(int direction=-1;direction<=1;direction+=2){
  motion.axis=axis;motion.direction=direction;
  for(int i=0;i<H*(W+4);i++)padded[i]=0x55aa;
  for(int elapsed=0;elapsed<=PANEL_MOTION_MS;elapsed+=16){
   panel_motion_compose(&motion,&pb,elapsed);
   for(int y=0;y<H;y++)for(int x=W;x<W+4;x++)assert(padded[y*(W+4)+x]==0x55aa);
   for(int y=0;y<H;y++)for(int x=0;x<W;x++){
    if(y<PANEL_MOTION_TOP||y>=PANEL_MOTION_BOTTOM)assert(padded[y*(W+4)+x]==0x55aa);
    else if(elapsed==PANEL_MOTION_MS)assert(padded[y*(W+4)+x]==motion.to[(y-PANEL_MOTION_TOP)*W+x]);
    else if(!elapsed)assert(padded[y*(W+4)+x]==motion.from[(y-PANEL_MOTION_TOP)*W+x]);
   }
  }
 }
 /* Exercise the actual rendering entry: navigation starts a finite motion,
  * telemetry on the same view does not, and the final frame is exact. */
 struct qpic_ctx preview={0};preview.bufs[0]=*b;memset(&panel_motion,0,sizeof(panel_motion));
 a.shell.tab=0;render(&preview,&a);assert(!panel_motion.active);
 shell_hit(&a,SH_TAB+4);render(&preview,&a);assert(panel_motion.active);
 panel_motion.began=now_ms()-PANEL_MOTION_MS;render_motion(&preview);assert(!panel_motion.active);
 assert(shell_preview_same_region_off(b,panel_motion.to,PANEL_MOTION_TOP,0,44,320,432));
 render(&preview,&a);assert(!panel_motion.active);
 /* Cached antialias masks and metrics match the original rasterizer. */
 assert(GLYPH_CACHE_SIZE >= 1531);
 const uint32_t codepoints[]={0x4e2d,0x56fd,'8',':',' '};
 for(size_t i=0;i<sizeof(codepoints)/sizeof(codepoints[0]);i++){
  struct panel_glyph*g=font_glyph(codepoints[i],20);unsigned char*cached=g->mask;
  assert(font_glyph(codepoints[i],20)->mask==cached);
  int w,h,x,y;float scale=stbtt_ScaleForPixelHeight(&g_font,20);
  unsigned char*reference=stbtt_GetCodepointBitmap(&g_font,scale,scale,(int)codepoints[i],&w,&h,&x,&y);
  assert(g->w==w&&g->h==h&&g->x==x&&g->y==y);
  if(reference)assert(g->mask&&!memcmp(reference,g->mask,(size_t)w*h));
  stbtt_FreeBitmap(reference,NULL);
 }
 sh_theme=0;cJSON_Delete(a.shell.snapshot);memset(&panel_motion,0,sizeof(panel_motion));
 puts("PASS: press-before-action, drag cancels press/tap, bounded navigation motion, fixed chrome, padded pitch, exact final frames and cached glyph masks");
}
static void shell_preview_reports(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);a.shell.tab=4;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,20);
 shell_pointer(&a,150,350,1,0);shell_pointer(&a,150,150,1,0);shell_pointer(&a,150,150,0,1);assert(a.shell.menu_page>0);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,21);
 shell_hit(&a,SH_SECTION+7);assert(!strcmp(a.shell.section,"diagnostics")&&a.shell.subpage);shell_hit(&a,SH_BACK);assert(!a.shell.subpage&&a.shell.menu_page>0);
 cJSON*r=cJSON_Parse("{\"title\":\"实际分流记录\",\"lines\":[\"设备：192.168.0.2\",\"目标：www.google.com\",\"规则：DomainSuffix\",\"匹配内容：google.com\",\"策略：美国专线\",\"这是长内容分页测试，完整保留中文字符，不能在边界丢掉文字，也不能把正文裁切为短暂提示。\"]}");
 for(int n=0;n<20;n++)cJSON_AddItemToArray(sh_get(r,"lines"),cJSON_CreateString("通知正文仅保存在内存中，不写入日志。"));
 sh_show_report(&a,r);cJSON_Delete(r);assert(a.shell.modal==6&&cJSON_GetArraySize(a.shell.report_lines)>12);
 shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,22);shell_pointer(&a,150,350,1,0);shell_pointer(&a,150,150,1,0);shell_pointer(&a,150,150,0,1);assert(a.shell.report_page==200);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,23);
 for(int n=0;n<20;n++){shell_pointer(&a,150,350,1,0);shell_pointer(&a,150,150,1,0);shell_pointer(&a,150,150,0,1);shell_render(b,&a);}assert(a.shell.report_page==a.shell.scroll_max);shell_hit(&a,SH_CANCEL);assert(!a.shell.report_lines&&!a.shell.modal);
 /* Report-item details survive an item backed by a transient snapshot. */
 cJSON*it=cJSON_Parse("{\"label\":\"短信预览\",\"type\":\"report\",\"detail\":\"这是一段合成测试正文。\"}");sh_open_item(&a,it);cJSON_Delete(it);assert(a.shell.modal==6);shell_hit(&a,SH_CANCEL);
 cJSON*picker=cJSON_Parse("{\"label\":\"短信收件箱\",\"type\":\"choice\",\"action\":\"sms.read\",\"confirm\":true,\"choices\":[{\"label\":\"合成消息\",\"args\":{\"page\":0,\"id\":7}},{\"label\":\"下一页\",\"action\":\"sms.list\",\"args\":{\"page\":1}}]}");
 sh_open_item(&a,picker);shell_hit(&a,SH_CHOICE+1);assert(a.shell.modal==2&&!strcmp(sh_str(a.shell.draft,"action",""),"sms.list")&&sh_num(a.shell.pending_args,"page",-1)==1);shell_hit(&a,SH_CANCEL);sh_close(&a);
 sh_open_item(&a,picker);cJSON_Delete(picker);shell_hit(&a,SH_CHOICE);assert(a.shell.modal==2&&!strcmp(sh_str(a.shell.draft,"action",""),"sms.read")&&sh_num(a.shell.pending_args,"id",-1)==7);sh_close(&a);
 a.shell.tab=0;shell_hit(&a,SH_SECTION+24);assert(a.shell.tab==4&&!strcmp(a.shell.section,"usage"));
 cJSON_Delete(a.shell.snapshot);puts("PASS: expanded menu routes, scrolling 16px reports, UTF8 wrapping, close cleanup, home usage entry");
}
/* Optional sanitized live schema: preview-only, never shipped as UI state. */
static void shell_preview_schema(struct drm_buf*b,const char*dir){
 const char*path=getenv("U60_PREVIEW_SCHEMA");if(!path)return;FILE*f=fopen(path,"rb");assert(f);char buf[65536];size_t n=fread(buf,1,sizeof(buf)-1,f);assert(feof(f));fclose(f);buf[n]=0;
 cJSON*r=cJSON_Parse(buf);assert(r);struct app a;shell_preview_fixture(&a);cJSON_Delete(a.shell.snapshot);a.shell.snapshot=r;panel_menu_layout(r);a.shell.tab=4;int page=24;cJSON*section;
 cJSON_ArrayForEach(section,sh_get(r,"sections")){sh_open_section(&a,sh_str(section,"id",""));int count=cJSON_GetArraySize(sh_get(section,"items"));for(int k=0;k*SH_PAGE_ITEMS<count;k++){a.shell.item_page=k*SH_PAGE_OFFSET;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,page++);}}
 if(sh_section(&a,"battery")){
  sh_open_section(&a,"battery");cJSON*items=sh_get(sh_section(&a,"battery"),"items");
  for(int n=0;n<cJSON_GetArraySize(items);n++)if(!strcmp(sh_str(cJSON_GetArrayItem(items,n),"id",""),"menu.battery_details")){
   for(int theme=0;theme<PANEL_THEME_COUNT;theme++){sh_theme=theme;a.shell.item_page=n*63;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,180+theme*2);
    shell_hit(&a,SH_ITEM+n);assert(a.shell.modal==6&&cJSON_GetArraySize(a.shell.report_lines)>0);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,181+theme*2);shell_hit(&a,SH_CANCEL);assert(!a.shell.modal);
   }sh_theme=0;break;
  }
 }
 if(sh_section(&a,"usage")){
  sh_open_section(&a,"usage");cJSON*items=sh_get(sh_section(&a,"usage"),"items");
  for(int i=0;i<cJSON_GetArraySize(items);i++){
   cJSON*it=cJSON_GetArrayItem(items,i);if(strcmp(sh_str(it,"type",""),"form")||cJSON_IsFalse(sh_get(it,"enabled")))continue;
   shell_hit(&a,SH_ITEM+i);assert(a.shell.modal==4&&a.shell.nfields==1);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,30+i);
   shell_hit(&a,SH_FIELD);assert(a.shell.editor==1&&a.shell.key_page==1);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,35+i);
   shell_hit(&a,SH_SEARCH_CLEAR);assert(!a.shell.values[0][0]);shell_hit(&a,SH_KEY+1);shell_hit(&a,SH_KEY+5);shell_hit(&a,SH_DONE);shell_hit(&a,SH_APPLY);
   assert(a.shell.modal==2);cJSON*f=cJSON_GetArrayItem(sh_get(it,"fields"),0);assert(!strcmp(sh_str(a.shell.pending_args,sh_str(f,"key",""),""),"15"));assert(cJSON_GetArraySize(a.shell.pending_args)==1);shell_hit(&a,SH_CANCEL);
  }
  puts("PASS: ledger first-page form/number keyboard/clear/edit/save confirmation sends only edited field");
 }
 for(int tab=2;tab<=3;tab++){
  sh_close(&a);a.shell.tab=tab;sh_open_section(&a,tab==2?"clash":"tailscale");shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,90+tab-2);
  if(tab==2){cJSON*items=sh_get(sh_section(&a,"clash"),"items"),*it;cJSON_ArrayForEach(it,items)if(!strcmp(sh_str(it,"id",""),"node")){sh_open_item(&a,it);shell_render(b,&a);shell_preview_write(b,dir,92);break;}}
 }
 sh_close(&a);cJSON_Delete(a.shell.snapshot);puts("PASS: sanitized live module schema rendered with valid hit targets");
}
static void shell_preview_root_navigation(struct drm_buf*b){
 struct app a;shell_preview_fixture(&a);
 /* Every page title must fit the 48..140 header slot while the back chevron is
  * shown. A hard clip at 90px used to truncate 4-6 glyph Chinese titles to
  * "XX与…"; the header now steps the font down, so all real titles fit. */
 for(size_t n=0;n<sizeof(sh_settings_titles)/sizeof(sh_settings_titles[0]);n++){
  const char *t=sh_settings_titles[n];int size=19;
  while(size>14&&text_width(t,size)>92)size--;
  assert(text_width(t,size)<=92);
 }
 for(size_t n=0;n<sizeof(sh_net_titles)/sizeof(sh_net_titles[0]);n++){
  const char *t=sh_net_titles[n];int size=19;
  while(size>14&&text_width(t,size)>92)size--;
  assert(text_width(t,size)<=92);
 }
 for(int tab=2;tab<=3;tab++){
  a.shell.tab=tab;sh_open_section(&a,tab==2?"clash":"tailscale");shell_render(b,&a);
  int back=0;for(int h=0;h<a.nhits;h++)if(a.hits[h].id==SH_BACK){assert(a.hits[h].x0==0&&a.hits[h].x1==44&&a.hits[h].y0==0&&a.hits[h].y1==44);back++;}assert(back==1);
  snprintf(a.shell.status,sizeof(a.shell.status),"操作完成");a.shell.status_until=now_ms()+10000;shell_render(b,&a);int found=0;back=0;for(int h=0;h<a.nhits;h++){if(a.hits[h].id==SH_STATUS)found=1;if(a.hits[h].id==SH_BACK)back++;}assert(found&&back==1);shell_preview_hits(&a);a.shell.status[0]=0;
  shell_hit(&a,SH_BACK);assert(a.shell.tab==0&&!a.shell.subpage);
 }
 a.shell.tab=1;sh_open_section(&a,"wifi");shell_render(b,&a);int found=0;for(int h=0;h<a.nhits;h++)if(a.hits[h].id==SH_BACK)found=1;assert(found);cJSON_Delete(a.shell.snapshot);
 puts("PASS: fixed 44px back on every detail page, independent action receipt, service roots return to home");
}
static void shell_preview_readonly(struct drm_buf*b){
 struct app a;shell_preview_fixture(&a);a.shell.tab=2;sh_open_section(&a,"clash");shell_render(b,&a);
 for(int i=0;i<a.nhits;i++)assert(a.hits[i].id!=SH_ITEM&&a.hits[i].id!=SH_ITEM+3&&a.hits[i].id!=SH_ITEM+4);
 shell_hit(&a,SH_ITEM);assert(!a.shell.modal&&!a.shell.draft);shell_hit(&a,SH_ITEM+1);assert(a.shell.modal==1);shell_hit(&a,SH_CANCEL);
 a.shell.tab=1;sh_open_section(&a,"wifi");shell_render(b,&a);for(int i=0;i<a.nhits;i++)assert(a.hits[i].id!=SH_ITEM+2);shell_hit(&a,SH_ITEM+2);assert(!a.shell.modal&&!a.shell.draft);
 cJSON*it=cJSON_GetArrayItem(sh_get(sh_section(&a,"wifi"),"items"),0);cJSON_AddBoolToObject(it,"enabled",0);shell_hit(&a,SH_ITEM);assert(!a.shell.modal);
 cJSON_Delete(a.shell.snapshot);puts("PASS: info and disabled rows have no hit or modal; editable controls remain reachable; stale hits recheck availability");
}
static void shell_preview_nav_icons(struct drm_buf*b){
 struct app a;shell_preview_fixture(&a);
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++)for(int tab=0;tab<5;tab++){
  sh_theme=theme;a.shell.tab=tab;shell_render(b,&a);
  for(int icon=0;icon<5;icon++){
   int pixels=0,group=icon==1?SH_NETWORK_COLOR:(icon==2||icon==3)?SH_SERVICE_COLOR:SH_DEVICE_COLOR;
   uint16_t ink=tab==icon?sh_category_ink(group):SH_MUTED;
   for(int y=439;y<458;y++)for(int x=icon*64+21;x<icon*64+43;x++)if(b->map[y*320+x]==ink)pixels++;
   assert(pixels>25);int hit=0;for(int n=0;n<a.nhits;n++)if(a.hits[n].id==SH_TAB+icon){assert(a.hits[n].y0==433&&a.hits[n].y1==480);hit++;}assert(hit==1);
  }
 }
 cJSON_Delete(a.shell.snapshot);sh_theme=0;puts("PASS: five visible native navigation icons with unchanged hit targets in every theme/tab");
}
static void shell_preview_theme_menu(struct drm_buf*b,const char*dir){
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++){
  struct app a;shell_preview_fixture(&a);sh_theme=theme;panel_menu_layout(a.shell.snapshot);
  for(int tab=0;tab<5;tab++){a.shell.tab=tab;a.shell.subpage=0;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,300+theme*10+tab);}
  a.shell.tab=2;sh_open_section(&a,"clash");shell_render(b,&a);
  shell_hit(&a,SH_ITEM);assert(a.shell.modal==1&&!strcmp(sh_str(a.shell.draft,"action",""),"clash.mode"));shell_hit(&a,SH_CANCEL);
  shell_hit(&a,SH_ITEM+1);assert(a.shell.modal==1&&!strcmp(sh_str(a.shell.draft,"action",""),"clash.select"));shell_hit(&a,SH_CANCEL);
  shell_hit(&a,SH_ITEM+2);assert(!a.shell.modal);
  cJSON_Delete(a.shell.snapshot);
 }
 sh_theme=0;puts("PASS: all palettes, sorted rendered row to action mapping, readonly rows stay inert");
}
static void shell_preview_scroll_gestures(struct drm_buf*b,const char*dir){
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++){
 sh_theme=theme;struct app a;shell_preview_fixture(&a);a.shell.tab=4;shell_render(b,&a);
 uint16_t before[320*480];memcpy(before,b->map,sizeof(before));
 shell_pointer(&a,130,350,1,0);shell_pointer(&a,130,300,1,0);shell_render(b,&a);shell_pointer(&a,130,180,1,0);shell_render(b,&a);shell_pointer(&a,130,180,0,1);
 assert(a.shell.menu_page==SH_PAGE_OFFSET&&!a.shell.subpage&&!a.shell.modal&&!a.shell.busy);shell_preview_hits(&a);
 assert(shell_preview_same_region(b,before,0,432,320,480));assert(shell_preview_same_region(b,before,198,0,320,44));
 /* All four rows remain complete, and a swipe cannot become an action. */
 int rows=0;for(int i=0;i<a.nhits;i++)if(a.hits[i].id>=SH_SECTION&&a.hits[i].id<SH_SECTION+30){assert(a.hits[i].y0>=78&&a.hits[i].y1<=426);assert(sh_new_theme()?(a.hits[i].y1-a.hits[i].y0>=44):(a.hits[i].y1-a.hits[i].y0==57));rows++;}assert(rows==(sh_new_theme()?6:4));
 shell_preview_write(b,dir,200+theme);
 int old=a.shell.menu_page;shell_pointer(&a,130,20,1,0);shell_pointer(&a,130,200,1,0);shell_pointer(&a,130,200,0,1);assert(a.shell.menu_page==old);
 shell_hit(&a,SH_TAB+1);shell_render(b,&a);shell_hit(&a,SH_TAB+4);shell_render(b,&a);assert(a.shell.menu_page==old);
 /* Daily eSIM is on the first page, and advanced/recovery remain reachable
  * with their original action identities after the display order changes. */
 shell_hit(&a,SH_PREV);shell_render(b,&a);assert(a.shell.menu_page==0);int esim_hit=0;for(int h=0;h<a.nhits;h++)if(a.hits[h].id==SH_SECTION+8)esim_hit++;assert(esim_hit==1);
 int esim_row=-1;for(int h=0;h<a.nhits;h++)if(a.hits[h].id==SH_SECTION+8)esim_row=h;assert(esim_row>=0);shell_hit(&a,SH_SECTION+8);assert(!strcmp(a.shell.section,"esim")&&a.shell.subpage&&!a.shell.busy);shell_render(b,&a);shell_hit(&a,SH_BACK);shell_render(b,&a);assert(!a.shell.subpage&&a.shell.menu_page==0);
 if(sh_new_theme()){shell_hit(&a,SH_NEXT);shell_render(b,&a);shell_hit(&a,SH_NEXT);shell_render(b,&a);assert(a.shell.menu_page==SH_PAGE_OFFSET);}
 else {shell_hit(&a,SH_NEXT);shell_render(b,&a);shell_hit(&a,SH_NEXT);shell_render(b,&a);assert(a.shell.menu_page==2*SH_PAGE_OFFSET);}
 int diagnostic=0,recovery=0,next=0;for(int h=0;h<a.nhits;h++){diagnostic+=a.hits[h].id==SH_SECTION+7;recovery+=a.hits[h].id==SH_FACTORY;next+=a.hits[h].id==SH_NEXT;}assert(diagnostic==1&&recovery==1&&next==0);shell_preview_hits(&a);shell_preview_write(b,dir,203+theme);
 /* The terminal-auth bypass page is appended last so every earlier page id
  * stays stable; it opens as its own page and is distinct from the factory
  * row that closes the list. */
 int bypass=0;for(int h=0;h<a.nhits;h++)bypass+=a.hits[h].id==SH_SECTION+10;assert(bypass==1);
 shell_hit(&a,SH_SECTION+10);assert(!strcmp(a.shell.section,"auth-bypass")&&a.shell.subpage);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,205+theme);shell_hit(&a,SH_BACK);assert(!a.shell.subpage);
 /* 96 nodes: bottom row mapping after multiple drags, no inadvertent select. */
 cJSON*it=shell_preview_large_choices(&a);sh_open_item(&a,it);shell_render(b,&a);
 for(int i=0;i<35;i++){shell_pointer(&a,100,390,1,0);shell_pointer(&a,100,160,1,0);shell_pointer(&a,100,160,0,1);shell_render(b,&a);assert(a.shell.modal==1&&!a.shell.pending_args);}
 assert(a.shell.choice_page==a.shell.scroll_max);shell_preview_hits(&a);int row=-1;
 for(int i=0;i<a.nhits;i++)if(a.hits[i].id==SH_CHOICE+95)row=i;assert(row>=0);
 int y=(a.hits[row].y0+a.hits[row].y1)/2;shell_pointer(&a,100,y,1,0);shell_pointer(&a,100,y,0,1);assert(a.shell.modal==2&&sh_num(a.shell.pending_args,"index",-1)==95);sh_close(&a);
 /* Long forms expose last field while fixed save/cancel remain separate. */
 cJSON*form=cJSON_CreateObject();cJSON_AddStringToObject(form,"type","form");cJSON_AddStringToObject(form,"action","preview.form");cJSON*fs=cJSON_AddArrayToObject(form,"fields");
 for(int i=0;i<24;i++){cJSON*f=cJSON_CreateObject();cJSON_AddStringToObject(f,"label","字段");cJSON_AddStringToObject(f,"key","key");cJSON_AddItemToArray(fs,f);}sh_open_item(&a,form);cJSON_Delete(form);shell_render(b,&a);
 for(int i=0;i<10;i++){shell_pointer(&a,100,370,1,0);shell_pointer(&a,100,120,1,0);shell_pointer(&a,100,120,0,1);shell_render(b,&a);}
 assert(a.shell.field_page==a.shell.scroll_max);shell_preview_hits(&a);row=-1;for(int i=0;i<a.nhits;i++)if(a.hits[i].id==SH_FIELD+23)row=i;assert(row>=0);
 y=(a.hits[row].y0+a.hits[row].y1)/2;shell_pointer(&a,100,y,1,0);shell_pointer(&a,100,y,0,1);assert(a.shell.editor&&a.shell.field==23);shell_render(b,&a);assert(!a.shell.scroll_offset);sh_close(&a);cJSON_Delete(a.shell.snapshot);
 }sh_theme=0;puts("PASS: all themes four complete menu rows, swipe page mapping, fixed chrome, remembered menu, last of 96 nodes, last of 24 fields");
}
static void shell_preview_management(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);
 cJSON *items=sh_get(sh_section(&a,"clash"),"items");
 cJSON_AddItemToArray(items,cJSON_Parse("{\"id\":\"add-rule\",\"label\":\"添加规则\",\"type\":\"form\",\"action\":\"preview.rule\",\"fields\":[]}"));
 panel_menu_layout(a.shell.snapshot);a.shell.tab=2;sh_open_section(&a,"clash");shell_render(b,&a);
 int link=-1;for(int i=0;i<cJSON_GetArraySize(items);i++)if(!strcmp(sh_str(cJSON_GetArrayItem(items,i),"type",""),"navigation"))link=i;
 assert(link>=0);shell_hit(&a,SH_ITEM+link);assert(!strcmp(a.shell.section,"clash-more")&&!a.shell.modal);shell_render(b,&a);shell_preview_hits(&a);
 int back=0;for(int i=0;i<a.nhits;i++)if(a.hits[i].id==SH_BACK)back=1;assert(back);shell_preview_write(b,dir,330);
 shell_hit(&a,SH_ITEM);assert(a.shell.modal==4&&!strcmp(sh_str(a.shell.draft,"action",""),"preview.rule"));shell_hit(&a,SH_CANCEL);shell_hit(&a,SH_BACK);assert(!strcmp(a.shell.section,"clash")&&a.shell.tab==2);
 cJSON*choice=cJSON_Parse("{\"label\":\"代理开关\",\"value\":\"开启代理\",\"type\":\"choice\",\"action\":\"preview.service\",\"confirm\":true,\"choices\":[{\"label\":\"开启代理\",\"args\":{\"operation\":\"start\"}},{\"label\":\"关闭代理 · 直连\",\"args\":{\"operation\":\"stop\"}}]}");
 sh_open_item(&a,choice);cJSON_Delete(choice);assert(sh_choice_current(&a,sh_choice_at(&a.shell,0)));assert(!sh_choice_current(&a,sh_choice_at(&a.shell,1)));cJSON_ReplaceItemInObject(a.shell.draft,"action",cJSON_CreateString("clash.service"));cJSON_ReplaceItemInObject(a.shell.draft,"value",cJSON_CreateString("开启"));assert(sh_choice_current(&a,sh_choice_at(&a.shell,0)));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,331);
 shell_hit(&a,SH_CHOICE+1);assert(a.shell.modal==2&&!strcmp(a.shell.message,"关闭代理 · 直连"));assert(!strcmp(sh_str(a.shell.pending_args,"operation",""),"stop"));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,332);shell_hit(&a,SH_CANCEL);assert(!a.shell.busy&&!a.shell.pending_args);
 a.shell.tab=0;a.shell.subpage=0;shell_render(b,&a);shell_preview_hits(&a);for(int i=0;i<a.nhits;i++)assert(a.hits[i].y1-a.hits[i].y0>=44);
 shell_hit(&a,SH_SECTION+25);assert(a.shell.tab==1&&!strcmp(a.shell.section,"clients"));
 sh_close(&a);
 for(int enabled=0;enabled<2;enabled++){
  cJSON*toggle_item=cJSON_Parse("{\"label\":\"Mac USB 联网\",\"type\":\"toggle\",\"action\":\"usb.macnet.mode\",\"confirm\":true,\"args\":{}}");
  cJSON_AddBoolToObject(sh_get(toggle_item,"args"),"enabled",enabled);sh_open_item(&a,toggle_item);cJSON_Delete(toggle_item);
  assert(a.shell.modal==2&&cJSON_IsTrue(sh_get(a.shell.pending_args,"enabled"))==enabled);
  assert(!strcmp(a.shell.message,enabled?"开启 Mac USB 联网":"关闭 Mac USB 联网"));
  shell_render(b,&a);shell_preview_hits(&a);shell_hit(&a,SH_CANCEL);assert(!a.shell.busy&&!a.shell.pending_args);
 }
 sh_close(&a);cJSON_Delete(a.shell.snapshot);puts("PASS: child management navigation/back, preserved action routing, current choices, selected confirmation, no write on cancel, home targets >=44px");
}
static void shell_preview_relay_input(struct drm_buf*b,const char*dir){
 struct app a;shell_preview_fixture(&a);
 cJSON*form=cJSON_Parse("{\"label\":\"测试上游\",\"type\":\"form\",\"action\":\"wifi.relay.connect\",\"enabled\":true,\"confirm\":false,\"fields\":[{\"key\":\"password\",\"label\":\"上游 Wi-Fi 密码\",\"kind\":\"password\",\"required\":true,\"minLength\":8,\"maxLength\":63}]}");
 sh_open_item(&a,form);cJSON_Delete(form);assert(a.shell.editor==1);
 for(int theme=0;theme<PANEL_THEME_COUNT;theme++){sh_theme=theme;for(int page=0;page<3;page++){shell_hit(&a,(int[]){SH_ALPHA,SH_DIGITS,SH_SYMBOLS}[page]);shell_render(b,&a);shell_preview_hits(&a);for(int h=0;h<a.nhits;h++){assert(a.hits[h].x1-a.hits[h].x0>=44);assert(a.hits[h].y1-a.hits[h].y0>=44);}shell_preview_write(b,dir,200+theme*3+page);}}
 shell_hit(&a,SH_DIGITS);for(int n=0;n<8;n++)shell_hit(&a,SH_KEY+n);assert(!strcmp(a.shell.values[0],"01234567"));
 shell_hit(&a,SH_ALPHA);shell_hit(&a,SH_SHIFT);shell_hit(&a,SH_KEY);shell_hit(&a,SH_SYMBOLS);shell_hit(&a,SH_KEY);assert(!strcmp(a.shell.values[0],"01234567A!"));
 memset(a.shell.values[0],'x',63);a.shell.values[0][63]=0;shell_hit(&a,SH_KEY);assert(strlen(a.shell.values[0])==63);
 shell_hit(&a,SH_DELETE);assert(strlen(a.shell.values[0])==62);shell_hit(&a,SH_REVEAL);shell_hit(&a,SH_DONE);assert(!a.shell.reveal);
 shell_hit(&a,SH_APPLY);assert(a.shell.busy&&a.shell.draft&&!a.shell.modal&&strlen(a.shell.values[0])==62);
 cJSON*error=cJSON_Parse("{\"ok\":false,\"message\":\"连接未完成，请修改后重试\"}");sh_action_result(&a,error);assert(a.shell.modal==4&&!a.shell.busy&&strlen(a.shell.values[0])==62);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,210);
 shell_hit(&a,SH_FIELD);shell_hit(&a,SH_DELETE);shell_hit(&a,SH_DONE);shell_hit(&a,SH_APPLY);assert(a.shell.busy);sh_action_result(&a,error);shell_hit(&a,SH_CANCEL);assert(!a.shell.draft&&!a.shell.values[0][0]);
 sh_action_result(&a,error);assert(a.shell.modal==3&&a.shell.status_until==0);shell_hit(&a,SH_CANCEL);assert(!a.shell.modal);cJSON_Delete(error);cJSON_Delete(a.shell.snapshot);sh_theme=0;
 puts("PASS: 44px password keys, direct modes, 63-character bound, concealed return, failed-connect draft retry and explicit error dismissal");
}
static cJSON*shell_preview_item(cJSON*s,const char*id){cJSON*i;cJSON_ArrayForEach(i,sh_get(s,"items"))if(!strcmp(sh_str(i,"id",""),id))return i;assert(0);return NULL;}
static void shell_preview_esim(struct drm_buf*b,const char*dir){
 const char*path=getenv("U60_ESIM_SCHEMA");if(!path)return;
 FILE*f=fopen(path,"rb");assert(f);char text[65536];size_t n=fread(text,1,sizeof(text)-1,f);assert(feof(f));fclose(f);text[n]=0;
 struct app a;shell_preview_fixture(&a);cJSON_Delete(a.shell.snapshot);a.shell.snapshot=cJSON_Parse(text);assert(a.shell.snapshot);panel_menu_layout(a.shell.snapshot);a.shell.tab=4;sh_theme=3;
 sh_open_section(&a,"esim");shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,600);
 cJSON*root=sh_section(&a,"esim"),*link=shell_preview_item(root,"esim.00000000000000000002");sh_open_item(&a,link);assert(!strcmp(a.shell.section,"esim.00000000000000000002"));
 cJSON*profile=sh_section(&a,a.shell.section);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,601);
 sh_open_item(&a,shell_preview_item(profile,"nickname"));assert(a.shell.modal==4);shell_hit(&a,SH_FIELD);assert(a.shell.editor);shell_hit(&a,SH_SEARCH_CLEAR);assert(!a.shell.values[0][0]);
 for(int k=0;k<70;k++)shell_hit(&a,SH_KEY);assert(strlen(a.shell.values[0])==64);shell_hit(&a,SH_DONE);shell_hit(&a,SH_APPLY);assert(a.shell.modal==2&&strlen(sh_str(a.shell.pending_args,"nickname",""))==64);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,602);shell_hit(&a,SH_CANCEL);assert(!a.shell.busy);
 sh_open_item(&a,shell_preview_item(profile,"delete"));shell_hit(&a,SH_APPLY);assert(a.shell.modal==4&&!a.shell.pending_args);shell_hit(&a,SH_FIELD);assert(a.shell.modal==5);shell_hit(&a,SH_CHOICE);assert(a.shell.modal==4);shell_hit(&a,SH_APPLY);assert(a.shell.modal==2&&!strcmp(sh_str(a.shell.pending_args,"confirm_name",""),"旧名称"));
 assert(!strcmp(sh_str(a.shell.pending_args,"expected_eid",""),"00000000000000000000000000000000"));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,603);shell_hit(&a,SH_CANCEL);shell_hit(&a,SH_BACK);assert(!strcmp(a.shell.section,"esim"));
 sh_open_item(&a,shell_preview_item(root,"esim-download"));assert(!strcmp(a.shell.section,"esim-download"));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,604);
 sh_open_item(&a,shell_preview_item(sh_section(&a,"esim-download"),"activation"));assert(a.shell.modal==4);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,609);shell_hit(&a,SH_APPLY);assert(a.shell.modal==4&&!a.shell.pending_args);
 snprintf(a.shell.values[0],SHELL_VALUE_CAP,"LPA:1$rsp.example.com$");memset(a.shell.values[0]+strlen(a.shell.values[0]),'A',500);a.shell.values[0][521]=0;strcpy(a.shell.values[1],"PRIVATE-CONFIRMATION");
 a.shell.message[0]=0;shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,605);
 uint16_t*form_before=malloc(320*480*2);assert(form_before);memcpy(form_before,b->map,320*480*2);strcpy(a.shell.values[3],"proxy");shell_render(b,&a);
 assert(shell_preview_same_region(b,form_before,24,305,275,326));assert(!shell_preview_same_region(b,form_before,24,331,275,355));free(form_before);strcpy(a.shell.values[3],"auto");
 shell_hit(&a,SH_FIELD);assert(a.shell.editor);shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,606);shell_hit(&a,SH_DONE);
 shell_hit(&a,SH_APPLY);assert(a.shell.modal==2&&strlen(sh_str(a.shell.pending_args,"activation_code",""))>510);assert(!strstr(a.shell.message,"AAAA")&&!strstr(a.shell.message,"PRIVATE"));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,607);shell_hit(&a,SH_CANCEL);assert(!a.shell.values[0][0]&&!a.shell.busy);
 shell_hit(&a,SH_BACK);sh_open_item(&a,shell_preview_item(root,"esim-notifications"));shell_render(b,&a);shell_preview_hits(&a);shell_preview_write(b,dir,608);
 sh_open_item(&a,shell_preview_item(sh_section(&a,a.shell.section),"send"));shell_hit(&a,SH_CHOICE);assert(a.shell.modal==2&&cJSON_GetArrayItem(sh_get(a.shell.pending_args,"seq"),0)->valueint==0);shell_hit(&a,SH_CANCEL);assert(!a.shell.busy);
 sh_close(&a);cJSON_Delete(a.shell.snapshot);sh_theme=0;puts("PASS: native eSIM navigation/back, rename byte limit/clear, required target selection, deletion confirmation/EID, long concealed download input, cancel cleanup and sequence-zero notification");
}
static int shell_preview_main(const char*dir){
 struct app a;struct drm_buf b={0};int page;
 /* Malformed or truncated labels from the backend cannot escape the buffer. */
 const char *invalid[]={"\xE4","\xE4\xB8","\xF0\x9F\x92","\x80","\xC0\xAF"};
 for(size_t t=0;t<sizeof(invalid)/sizeof(invalid[0]);t++){char*owned=strdup(invalid[t]);const char*q=owned;while(*q){const char*before=q;assert(utf8_next(&q)==0x3f);assert(q>before&&q<=owned+strlen(owned));}free(owned);}
 const char*q="中";assert(utf8_next(&q)==0x4e2d&&!*q);
 if(font_load()<0)return 1;b.pitch=640;b.size=320*480*2;b.map=calloc(320*480,2);
 shell_preview_esim(&b,dir);shell_preview_live_regressions(&b);shell_preview_beacon(&b,dir,3,500);shell_preview_beacon(&b,dir,1,510);shell_preview_motion(&b,dir);shell_preview_statusbar(&b,dir);shell_preview_battery_power(&b,dir);shell_preview_usb_badge(&b,dir);shell_preview_readonly(&b);shell_preview_root_navigation(&b);
 for(page=0;page<15;page++){
  shell_preview_fixture(&a);
  if(page<5)a.shell.tab=page;
  else if(page==5){a.shell.tab=1;sh_open_section(&a,"wifi");}
  else if(page<13){a.shell.tab=1;sh_open_section(&a,"wifi");sh_open_item(&a,cJSON_GetArrayItem(sh_get(sh_section(&a,"wifi"),"items"),1));
   if(page>=7&&page<=10){shell_hit(&a,SH_FIELD+1);if(page==8)shell_hit(&a,SH_REVEAL);if(page==9)a.shell.key_page=1;if(page==10)a.shell.key_page=2;}
   if(page==11)shell_hit(&a,SH_FIELD+2);
   if(page==12){sh_close(&a);sh_open_item(&a,cJSON_GetArrayItem(sh_get(sh_section(&a,"wifi"),"items"),2));}
  }else if(page==13){a.shell.tab=3;sh_open_item(&a,cJSON_GetArrayItem(sh_get(sh_section(&a,"tailscale"),"items"),2));}
  else a.shell.power_open=1;
  shell_render(&b,&a);shell_preview_hits(&a);shell_preview_write(&b,dir,page);sh_close(&a);cJSON_Delete(a.shell.snapshot);
 }
 /* The optional per-device network module is intentionally a read-only
  * pointer on the small screen; capture its second network-menu page and
  * detail view so UI review covers the learned capability on both surfaces. */
 shell_preview_fixture(&a);a.shell.tab=1;a.shell.menu_page=SH_PAGE_OFFSET;shell_render(&b,&a);shell_preview_hits(&a);shell_preview_write(&b,dir,400);
 sh_open_section(&a,"network-control");shell_render(&b,&a);shell_preview_hits(&a);shell_preview_write(&b,dir,401);sh_close(&a);cJSON_Delete(a.shell.snapshot);
 /* A new snapshot cannot destroy the open form or its unsaved edits. */
 shell_preview_fixture(&a);sh_open_item(&a,cJSON_GetArrayItem(sh_get(sh_section(&a,"wifi"),"items"),1));shell_hit(&a,SH_FIELD);shell_hit(&a,SH_KEY);assert(!strcmp(a.shell.values[0],"U60-PROa"));cJSON_Delete(a.shell.snapshot);a.shell.snapshot=cJSON_CreateObject();assert(!strcmp(a.shell.values[0],"U60-PROa"));assert(!strcmp(sh_str(a.shell.draft,"label",""),"无线名称与密码"));shell_hit(&a,SH_DONE);shell_hit(&a,SH_FIELD+2);assert(a.shell.modal==5);shell_hit(&a,SH_CHOICE);assert(!strcmp(a.shell.values[2],"2g"));assert(a.shell.modal==4);
 shell_hit(&a,SH_FIELD);memset(a.shell.values[0],'x',SHELL_VALUE_CAP-1);a.shell.values[0][SHELL_VALUE_CAP-1]=0;shell_hit(&a,SH_KEY);assert(strlen(a.shell.values[0])==SHELL_VALUE_CAP-1);strcpy(a.shell.values[0],"中文");shell_hit(&a,SH_DELETE);assert(!strcmp(a.shell.values[0],"中"));shell_hit(&a,SH_DONE);shell_hit(&a,SH_CANCEL);assert(!a.shell.draft);cJSON_Delete(a.shell.snapshot);
 shell_preview_relay_input(&b,dir);shell_preview_management(&b,dir);shell_preview_nav_icons(&b);shell_preview_scroll_gestures(&b,dir);shell_preview_theme_menu(&b,dir);shell_preview_search_tests(&b,dir);shell_preview_reports(&b,dir);shell_preview_schema(&b,dir);
 /* Verify bit-exact sh_surface corner AA, update badge/slots, swipe gestures, and busy hit shielding. */
 {
  uint16_t *ref_px=calloc(320*480,2),*opt_px=calloc(320*480,2);assert(ref_px&&opt_px);
  struct drm_buf ob={.pitch=640,.size=320*480*2,.map=opt_px};
  int saved_theme=sh_theme;sh_theme=3;draw_clip_top=0;draw_clip_bottom=H;
  const int rects[][5]={{16,80,304,204,12},{16,300,304,397,15},{12,377,104,423,10},{20,20,36,36,8},{40,40,48,48,2},{60,60,80,80,1},{90,90,120,110,0}};
  for(size_t ri=0;ri<sizeof(rects)/sizeof(rects[0]);ri++){
   for(int p=0;p<320*480;p++)ref_px[p]=opt_px[p]=(uint16_t)((p*37)&0xffff);
   int x0=rects[ri][0],y0=rects[ri][1],x1=rects[ri][2],y1=rects[ri][3],r=rects[ri][4];uint16_t c=SH_CARD;
   sh_surface(&ob,x0,y0,x1,y1,r,c);
   for(int y=y0-1;y<y1+1;y++){if(y<0||y>=480)continue;for(int x=x0-1;x<x1+1;x++){if(x<0||x>=320)continue;int cov=sh_aa_coverage(sh_round_distance(x+.5f,y+.5f,x0,y0,x1,y1,r));if(cov)ref_px[y*320+x]=sh_mix(ref_px[y*320+x],c,cov);}}
   assert(memcmp(ref_px,opt_px,320*480*2)==0);
  }
  free(ref_px);free(opt_px);

  struct app pa;shell_preview_fixture(&pa);sh_theme=3;
  cJSON*d=sh_get(pa.shell.snapshot,"data");
  cJSON_AddItemToObject(d,"update",cJSON_Parse("{\"ok\":true,\"available_count\":2,\"rollback_ready\":true}"));
  cJSON_AddItemToArray(sh_get(pa.shell.snapshot,"sections"),cJSON_Parse("{\"id\":\"update\",\"title\":\"系统更新\",\"items\":[{\"id\":\"update.check\",\"label\":\"检查通道更新\",\"value\":\"发现 2 项更新 · 4.2 MiB\",\"type\":\"action\",\"action\":\"update.check\",\"enabled\":true},{\"id\":\"update.slots\",\"label\":\"引擎槽与回滚\",\"value\":\"5 个槽位 · 可一键回退\",\"type\":\"navigation\",\"section\":\"update-slots\",\"enabled\":true}]}"));
  cJSON_AddItemToArray(sh_get(pa.shell.snapshot,"sections"),cJSON_Parse("{\"id\":\"update-slots\",\"title\":\"引擎槽与回滚\",\"parent\":\"update\",\"items\":[{\"id\":\"companion\",\"label\":\"伴侣主程序与网页\",\"value\":\"0.2.4 → 0.2.5\",\"type\":\"report\",\"detail\":\"当前 0.2.4\",\"enabled\":true}]}"));
  panel_menu_layout(pa.shell.snapshot);
  /* Nav badge dot stays crisp while preserving all 5 nav icon ink assertions. */
  pa.shell.tab=4;pa.shell.subpage=0;shell_render(&b,&pa);shell_preview_hits(&pa);
  assert(b.map[440*320+302]==SH_CYAN);
  /* Horizontal swipe left/right turns Settings pages cleanly. */
  assert(pa.shell.menu_page==0);
  shell_pointer(&pa,240,220,1,0);shell_pointer(&pa,150,222,1,0);shell_pointer(&pa,150,222,0,1);
  assert(pa.shell.menu_page==SH_PAGE_OFFSET);shell_render(&b,&pa);
  shell_pointer(&pa,120,220,1,0);shell_pointer(&pa,210,218,1,0);shell_pointer(&pa,210,218,0,1);
  assert(pa.shell.menu_page==0);shell_render(&b,&pa);
  /* Open update -> update-slots, then left-edge swipe back twice! */
  shell_hit(&pa,SH_SECTION+11);assert(pa.shell.subpage&&!strcmp(pa.shell.section,"update"));shell_render(&b,&pa);shell_preview_hits(&pa);shell_preview_write(&b,dir,700);
  shell_hit(&pa,SH_ITEM+1);assert(pa.shell.subpage&&!strcmp(pa.shell.section,"update-slots"));shell_render(&b,&pa);shell_preview_hits(&pa);shell_preview_write(&b,dir,701);
  shell_pointer(&pa,12,220,1,0);shell_pointer(&pa,92,224,1,0);shell_pointer(&pa,92,224,0,1);
  assert(pa.shell.subpage&&!strcmp(pa.shell.section,"update"));shell_render(&b,&pa);
  shell_pointer(&pa,10,220,1,0);shell_pointer(&pa,88,216,1,0);shell_pointer(&pa,88,216,0,1);
  assert(!pa.shell.subpage&&pa.shell.tab==4);
  /* Busy overlay shields covered hits in y=325..422 while preserving bottom nav. */
  pa.shell.busy=1;snprintf(pa.shell.status,sizeof(pa.shell.status),"正在核验通道签名清单…");
  shell_render(&b,&pa);shell_preview_hits(&pa);shell_preview_write(&b,dir,702);
  for(int hi=0;hi<pa.nhits;hi++){int ov=pa.hits[hi].x0<308&&pa.hits[hi].x1>12&&pa.hits[hi].y0<422&&pa.hits[hi].y1>325;assert(!ov);}
  sh_theme=saved_theme;cJSON_Delete(pa.shell.snapshot);
  puts("PASS: bit-exact sh_surface corner AA, 12-tile settings & update badge, horizontal page swipe, left-edge back gesture, and busy hit-shielding");
 }
 free(b.map);puts("PASS: 20 native shell states; nonoverlapping hits; draft isolation; 96-choice search, region aliases, scrolling, refreshed snapshot selection args, cancel/clear, field choice mapping, UTF-8 and buffer bounds");return 0;
}
