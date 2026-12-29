// Navigation only. Recording modes are owned by the native camera.
static int from_hub,quick_ssh,quick_files,last_media,return_hub,back_page;
static void enter_hub(void){
    reset_fields();clear_password();
    memset(&networks,0,sizeof networks);
    wifi_visible=4;screen=HUB;wifi_dirty=1;prompt=0;
    quick_ssh=quick_files=0;
    confirm=0;in_history=0;
}
static void hub_row(int id,int y,int height,const char *title,const char *value,uint32_t tint){
    int w=portrait?400:712;
    AcRect r={14,y,w-14,y+height};
    make_hit(r,wifi_keys[id]);box(r,0xff252525);
    make_text(panel,(AcRect){18,y,portrait?194:220,y+height},title,white);
    make_text(panel,(AcRect){portrait?191:410,y,w-52,y+height},value,tint);
    int x=w-39,m=y+height/2;
    for(int i=0;i<6;i++){
        box((AcRect){x-i*2,m+i*2-1,x+4-i*2,m+i*2+3},0xff929292);
        box((AcRect){x-i*2,m-i*2-1,x+4-i*2,m-i*2+3},0xff929292);
    }
}
enum {CONFIGURED_FLAG=1,CHARGE_FLAG=2,MEDIA_ERR=4,CARD_FLAG=8,SSH_FLAG=16,WLAN_FLAG=32,AP_FLAG=64};
static void show_hub(void){
    const int ready=!strcmp(networks.mode,"hub")&&networks.count==1;
    const unsigned f=ready?networks.rows[0].flags:0;
    const unsigned phase=ac_status.job&255;
    int count=ready?networks.rows[0].freq:-1;
    int w=portrait?400:712;
    uint32_t green=0xff87dc72,dim=0xffbfbfbf;
    button(0,(AcRect){12,6,112,62},"返回",gray);
    if(screen==HUB){
        make_text(panel,(AcRect){116,5,w-150,62},portrait?"NAS":"Wi-Fi  /  NAS",white);
        button(1,(AcRect){w-149,6,w-12,62},"扫码管理",gray);
        int y=portrait?95:78,h=portrait?180:94;
        hub_row(2,y,h,"Wi-Fi",!ready?"--":f&WLAN_FLAG?"已连接":f&AP_FLAG?"相机热点":"未连接",f&WLAN_FLAG?green:dim);
        hub_row(3,y+h+10,h,"SSH",!ready?"--":f&SSH_FLAG?"已开启":"已关闭",f&SSH_FLAG?green:dim);
        char pending[48]="--";
        if(count>0)snprintf(pending,sizeof pending,"待备份 %d",count);
        const char *summary=!ready?"--":running(phase)?"备份中":paused_phase(phase)?"已暂停":!(f&CONFIGURED_FLAG)?"未设置":f&MEDIA_ERR?"检查存储":count==0?"无新增":pending;
        hub_row(4,y+2*(h+10),h,"无线备份",summary,gold);
        return;
    }
    if(screen==SCOPE){
        make_text(panel,(AcRect){116,5,w-115,62},"备份设置",white);
        int y=portrait?95:78,h=portrait?145:84;
        const char *auto_text=prompt==5?"确认开启":!ready?"--":f&CHARGE_FLAG?"已开启":"已关闭";
        hub_row(5,y,h,"接电备份",auto_text,prompt==5?gold:f&CHARGE_FLAG?green:dim);
        hub_row(7,y+h+10,h,"选择素材","",dim);
        hub_row(10,y+2*h+20,h,"NAS 设置","",dim);
        const char *hint=!strcmp(networks.state,"busy")?"相机正在使用":!strcmp(networks.state,"saveerror")?"保存失败":!strcmp(networks.state,"nosetup")?"请先设置 NAS":"";
        if(*hint)make_text(panel,(AcRect){4,y+3*h+20,w-4,y+3*h+68},hint,gold);
        return;
    }
    make_text(panel,(AcRect){112,5,w-112,62},"无线备份",white);
    button(10,(AcRect){w-112,6,w-12,62},"设置",gray);
    char text[64]="正在检查";
    if(ready&&!(f&CONFIGURED_FLAG))strcpy(text,"请先设置 NAS");
    else if(!strcmp(networks.state,"offline"))strcpy(text,"服务未连接");
    else if(count>0)snprintf(text,sizeof text,"待备份 %d 个文件",count);
    else if(count==0&&phase==VERIFIED)snprintf(text,sizeof text,"已核验 %u 个文件",(unsigned)(ac_status.job>>36)&0xfffff);
    else if(count==0)strcpy(text,"没有新文件");
    int y=portrait?165:102;
    make_text(panel,(AcRect){10,y,w-10,y+62},text,phase==VERIFIED&&count==0?green:white);
    const char *scope=!ready?"":f&MEDIA_ERR?"请检查存储":f&CARD_FLAG?"内置存储 + SD 卡":"内置存储";
    make_text(panel,(AcRect){10,y+65,w-10,y+118},scope,f&MEDIA_ERR?gold:dim);
    int top=portrait?425:252;
    button(9,(AcRect){28,top,w-28,top+78},!ready?"请稍候":!(f&CONFIGURED_FLAG)?"扫码设置":count==0?"检查备份":"立即备份",ready?gold:gray);
    button(8,(AcRect){w/2-100,top+86,w/2+100,top+144},"备份记录",dark);
}
static void hub_input(int n){
    unsigned flags=networks.rows[0].flags;
    int ready=!strcmp(networks.mode,"hub")&&networks.count==1;
    unsigned phase=ac_status.job&255;
    if(n==0){
        if(screen==SCOPE)screen=BACKUP;
        else if(screen==BACKUP&&from_hub==1)screen=HUB;
        else close_pending=1;
        prompt=0;return;
    }
    if(!ready||ac_status.operation)return;
    if(n==2){memset(&networks,0,sizeof networks);screen=LIST;wifi_visible=1;prompt=0;wifi_request("scan","","");return;}
    if(n==3){
        quick_ssh=1;screen=SSH_VIEW;wifi_visible=3;prompt=flags&SSH_FLAG?10:11;prompt_start=ew.ticks();return;
    }
    if(n==4&&!running(phase)&&!paused_phase(phase)){screen=BACKUP;return;}
    if(n==10){
        if(screen==BACKUP)screen=SCOPE;
        else{screen=TOOLS;wifi_visible=2;prompt=0;back_page=SCOPE;}
        return;
    }
    if(n==5){
        int enable=!(flags&CHARGE_FLAG);
        if(enable){
            if(prompt!=5||ew.ticks()-prompt_start>=8000){prompt=5;prompt_start=ew.ticks();return;}
            if(ew.ticks()-prompt_start<400)return;
        }
        if(tools_request(enable?"auto-on":"auto-off","",NULL))prompt=0;
        return;
    }
    if(n==7&&!running(phase)){memset(&networks,0,sizeof networks);screen=FILES;wifi_visible=2;media_page=last_media;quick_files=1;tool_prompt=-1;return;}
    if(n==1&&running(phase))return;
    int pending=networks.rows[0].freq;
    back_page=screen;
    leave_tools();
    if(n==1||(n==9&&!(flags&CONFIGURED_FLAG))){return_hub=1;ac_status.operation=4;}
    else if(n==8&&!running(phase)){in_history=1;history_index=0;history_changed=1;}
    else if(n==9&&!running(phase)&&phase!=OFFLINE)ac_status.operation=pending==0?9:1;
}
