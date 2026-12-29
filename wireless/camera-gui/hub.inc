// The settings menu and the automatic countdown share the local status feed.
static uint64_t shown_job;
static unsigned shown_op;
static void enter_hub(void){
    reset_fields();clear_password();
    memset(&networks,0,sizeof networks);
    wifi_visible=4;screen=HUB;wifi_dirty=1;prompt=0;
}
enum {HAS_NAS=1,SSH_ON=16,WLAN_ON=32,AP_ON=64};
static void hub_row(int id,int i,const char *title,const char *value,uint32_t tint){
    int w=portrait?400:712,h=portrait?180:94,y=(portrait?95:78)+i*(h+10);
    AcRect r={14,y,w-14,y+h};
    make_hit(r,wifi_keys[id]);box(r,0xff252525);
    make_text(panel,(AcRect){18,y,portrait?194:220,y+h},title,white);
    make_text(panel,(AcRect){portrait?191:410,y,w-52,y+h},value,tint);
    int x=w-39,m=y+h/2;
    for(int j=0;j<6;j++){
        box((AcRect){x-j*2,m+j*2-1,x+4-j*2,m+j*2+3},0xff929292);
        box((AcRect){x-j*2,m-j*2-1,x+4-j*2,m-j*2+3},0xff929292);
    }
}
static const char *backup_status(char *line,size_t len,unsigned phase,int pending,int configured){
    unsigned pct=(shown_job>>8)&255;
    if(shown_op)return "请稍候";
    if(phase==OFFLINE||!strcmp(networks.state,"offline"))return "服务未连接";
    if(running(phase)){
        if(transferring(phase))snprintf(line,len,"%s  %u / %u",phase==UPLOAD?"上传中":"检查中",
            (unsigned)(shown_job>>16)&0xfffff,(unsigned)(shown_job>>36)&0xfffff);
        else if(phase==POWERDOWN||phase==COUNTDOWN)snprintf(line,len,"%u 秒后%s",pct,phase==POWERDOWN?"关机":"备份");
        else return phase==STOPPING?"正在停止":"连接中";
        return line;
    }
    if(paused_phase(phase))return "已暂停";
    if(!configured)return "未设置";
    switch(phase){
        case AUTH_FAILED:return "请检查密码";
        case NO_SHARE:case DENIED:return "请检查 SMB 设置";
        case NO_POWER:case LOW:return "请接上电源";
        case HOT:return "温度过高";
        case STORAGE:return "请检查存储";
        case NETWORK:case RESTORE_FAILED:return "请检查 Wi-Fi";
        case UNREACHABLE:return "连接失败";
        case SHOOTING:case DEFERRED:return "相机正在使用";
        case CHANGED:return "请稍后重试";
        case FULL:return "空间不足";
        case CONFLICT:return "同名文件不同";
        case MISMATCH:return "检查未通过";
        case FAILED:case SAVE_FAILED:case INTERRUPTED:return "未完成";
        case CANCELLED:return "已取消";
        case CONFIGURED:return "设置已保存";
    }
    if(pending>0){snprintf(line,len,"待备份 %d 个",pending);return line;}
    if(phase==VERIFIED)return "备份完成";
    if(pending==0||phase==EMPTY)return "没有新文件";
    return "检查中";
}
enum { SETTINGS_HOME, TARGET, POLICY };
static int section,await_setup;
enum { CHARGE=1, PHOTOS=2, EXTRAS=4, CAN_JOIN=8, NEED_TRUST=16, AWAKE=32, WEB_ONLY=64, TESTING=128, TEST_DONE=256 };
static int can_start(unsigned flags,int prefs){
    return (flags&HAS_NAS)&&!(prefs&NEED_TRUST)&&((flags&WLAN_ON)||(prefs&CAN_JOIN));
}
static void settings_row(int id,int i,const char *name,const char *value){
    int w=portrait?400:712,h=portrait?144:74,y=72+i*(h+7);
    AcRect r={12,y,w-12,y+h};
    make_hit(r,wifi_keys[id]);box(r,0xff252525);
    make_text(panel,(AcRect){16,y,portrait?222:280,y+h},name,white);
    make_text(panel,(AcRect){portrait?220:400,y,w-38,y+h},value,0xffcecece);
    for(int j=0;j<6;j++){
        int x=w-32-j*2,m=y+h/2;
        box((AcRect){x,m+j*2-1,x+4,m+j*2+3},0xff929292);
        box((AcRect){x,m-j*2-1,x+4,m-j*2+3},0xff929292);
    }
}
static void show_config(unsigned f,int p,int ready){
    int w=portrait?400:712;
    button(0,(AcRect){12,6,108,62},"返回",gray);
    const char *title=section==POLICY?"备份设置":section==TARGET?"备份目标":"Wi-Fi / NAS";
    if((running(ac_status.job&255)&&section!=TARGET)||!strcmp(networks.state,"busy"))title="请稍后再试";
    if(!strcmp(networks.state,"failed")||!strcmp(networks.state,"invalid"))title="保存失败";
    make_text(panel,(AcRect){108,5,w-76,63},title,white);
    if(!ready){
        make_text(panel,(AcRect){10,120,w-10,260},!strcmp(networks.state,"offline")?"服务未连接":"正在检查",white);
        return;
    }
    if(section==POLICY){
        settings_row(5,0,"接电自动备份",p&CHARGE?"开":"关");
        settings_row(6,1,"备份完成后",f&4?"关机":p&AWAKE?"保持开机":"默认");
        settings_row(7,2,"包含照片",p&PHOTOS?"是":"否");
        settings_row(8,3,"预览和录音",p&EXTRAS?"开":"关");
        return;
    }
    if(section==TARGET){
        int online=f&WLAN_ON,trust=p&NEED_TRUST;
        if(await_setup&&(p&TESTING)){
            make_text(panel,(AcRect){8,122,w-8,236},"正在测试连接",white);return;
        }
        const char *msg=!online?"先连接 Wi-Fi":trust?"允许在此网络备份？":f&HAS_NAS?"已设置备份目标":"设置保存位置";
        const char *hint=!online?"连接 NAS 所在的网络":trust?networks.rows[0].name:"手机和相机连接同一网络";
        if(await_setup&&(p&TEST_DONE)){
            unsigned phase=ac_status.job&255;
            if(phase==CONFIGURED&&(f&HAS_NAS)){
                make_text(panel,(AcRect){8,98,w-8,200},"备份目标已保存",white);
                button(11,(AcRect){24,228,w-24,310},"完成",gold);return;
            }
            if(!running(phase)&&phase!=PAIRING){
                msg="未能保存";
                hint=phase==AUTH_FAILED?"请检查用户名和密码":phase==NO_SHARE?"请检查共享名":phase==DENIED?"没有写入权限":"请检查网络和 NAS 设置";
            }
        }
        int y=portrait?300:218;
        make_text(panel,(AcRect){8,88,w-8,148},msg,white);
        make_text(panel,(AcRect){8,146,w-8,207},hint,0xffcecece);
        button(9,(AcRect){24,y,w-24,y+76},working()||(f&8)?"请稍候":!online?"连接 Wi-Fi":trust?"允许备份":"手机扫码设置",gold);
        if(online&&!trust&&!(p&WEB_ONLY))button(10,(AcRect){24,y+86,w-24,y+162},"在相机上设置",gray);
        return;
    }
    settings_row(2,0,"无线网络",f&WLAN_ON?"已连接":f&AP_ON?"相机热点":"未连接");
    settings_row(1,1,"备份目标",f&HAS_NAS?"已设置":"未设置");
    settings_row(5,2,"备份设置",!(f&HAS_NAS)?"未设置":p&CHARGE?"接电备份":"手动");
    settings_row(3,3,"SSH",f&SSH_ON?"已开启":"已关闭");
}

static void show_hub(void){
    shown_job=ac_status.job;shown_op=ac_status.operation;
    const unsigned phase=shown_job&255;
    const int ready=!strcmp(networks.mode,"hub")&&networks.count==1;
    const unsigned f=ready?networks.rows[0].flags:0;
    if(!auto_panel){show_config(f,networks.rows[0].db,ready);return;}
    int w=portrait?400:712, y=portrait?475:286, h=portrait?180:94;
    const uint32_t green=0xff87dc72,dim=0xffbfbfbf;
    button(0,(AcRect){12,6,112,62},"返回",gray);
    make_text(panel,(AcRect){113,5,w-106,62},"设备管理",white);
    hub_row(2,0,"连接 Wi-Fi",!ready?"--":f&WLAN_ON?"已连接":f&AP_ON?"相机热点":"未连接",f&WLAN_ON?green:dim);
    hub_row(3,1,"SSH",!ready?"--":f&SSH_ON?"已开启":"已关闭",f&SSH_ON?green:dim);
    char line[80];
    const char *status=ready?backup_status(line,sizeof line,phase,networks.rows[0].freq,f&HAS_NAS):"请稍候";
    int right=w-(portrait?115:144);
    AcRect backup={14,y,right-8,y+h};
    make_hit(backup,wifi_keys[4]);box(backup,0xff252525);
    make_text(panel,(AcRect){16,y,portrait?right:220,portrait?y+h/2:y+h},paused_phase(phase)?"继续备份":"备份",gold);
    make_text(panel,(AcRect){portrait?14:220,portrait?y+h/2:y,right-8,y+h},status,
        phase==VERIFIED&&networks.rows[0].freq==0?green:dim);
    if(transferring(phase)){
        int end=14+(right-22)*(int)((shown_job>>8)&255)/100;
        if(end>14)box((AcRect){14,y+h-5,end,y+h},gold);
    }
    const char *control=phase==COUNTDOWN||phase==POWERDOWN?"取消":transferring(phase)?"暂停":
       running(phase)?"请稍候":"设置";
    button(1,(AcRect){right,y,w-14,y+h},control,gray);
}
static void hub_input(int n){
    if(n==0&&section){section=SETTINGS_HOME;return;}
    if(n==0){if(auto_panel)dismiss_auto=1;close_pending=1;return;}
    if(ac_status.operation||strcmp(networks.mode,"hub")||!networks.count)return;
    unsigned f=networks.rows[0].flags,phase=ac_status.job&255;
    if(running(phase)){
        if((auto_panel||!panel)&&n==1&&phase==(shown_job&255)){
            if(phase==COUNTDOWN||phase==POWERDOWN)ac_status.operation=2;
            else if(transferring(phase))ac_status.operation=7;
        }
        return;
    }
    if(running(shown_job&255)||phase==PAIRING)return;
    int p=networks.rows[0].db;
    if(section==POLICY){
        const char *op=n==5?(p&CHARGE?"charge0":"charge1"):
            n==6?(f&4?"awake":p&AWAKE?"idle":"poweroff"):
            n==7?(p&PHOTOS?"photos0":"photos1"):
            n==8?(p&EXTRAS?"sidecars0":"sidecars1"):NULL;
        if(op&&!working())tools_request("pref",op,NULL);
        return;
    }
    if(section==TARGET){
        if(n==11){section=SETTINGS_HOME;await_setup=0;return;}
        if(working()||(f&8))return;
        if(n==9){
            if(!(f&WLAN_ON))n=2;
            else if(p&NEED_TRUST){wifi_request("allow",networks.rows[0].name,"");return;}
            else{await_setup=1;ac_status.operation=4;return;}
        }else if(n!=10 || !(f&WLAN_ON)||(p&(NEED_TRUST|WEB_ONLY)))return;
    }else if(n==5||n==1||(n==4&&!can_start(f,p))){
        await_setup=0;
        section=n==5&&(f&HAS_NAS)?POLICY:TARGET;
        if(section==POLICY||(f&WLAN_ON))return;
        n=2;
    }
    if(n==2){
        memset(&networks,0,sizeof networks);screen=LIST;wifi_visible=1;prompt=0;wifi_request("scan","","");return;
    }
    if(n==3){
        screen=SSH_VIEW;wifi_visible=3;prompt=f&SSH_ON?10:11;prompt_start=ew.ticks();return;
    }
    if(n==10){
        reset_fields();memset(&networks,0,sizeof networks);
        screen=FORM;wifi_visible=2;return;
    }
    if(n==4&&phase!=OFFLINE)ac_status.operation=(shown_job>>56)?3:1;
}
