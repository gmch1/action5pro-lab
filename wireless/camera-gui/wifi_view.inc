// Included by ui.c to keep all EW access on the registered UI thread.
enum {LIST,DETAIL,KEYS,FORM,SSH_VIEW,HUB};
static int editor=-1,form_ready;
static char fields[5][64];
static void reset_fields(void){
    volatile char *v=(volatile char *)fields;
    for(unsigned i=0;i<sizeof(fields);i++)v[i]=0;
    editor=-1;form_ready=0;
}
static WifiList networks;
static WifiRow selected, displayed[3];
static int screen,tab,page_index,wifi_dirty,shifted,symbols,prompt,choice=-1;
static char password[64];
static uint32_t prompt_start;
static void *wifi_group,*mask_label;
static const uint32_t gold=0xff36ceff, dark=0xff161616, gray=0xff333333, white=0xffffffff;
static const char *const keyboard[]={
    "1234567890qwertyuiopasdfghjkl_zxcvbnm-./",
    "1234567890QWERTYUIOPASDFGHJKL_ZXCVBNM-./",
    "!@#$%^&*()[]{}<>+=|~:;,.?/'\"`-\\_!@#&*+?="
};
static void clear_password(void){
    volatile char *p=password;
    for(unsigned i=0;i<sizeof(password);i++)p[i]=0;
}
static void wifi_reset(void){
    clear_password();reset_fields();wifi_visible=0;wifi_group=NULL;mask_label=NULL;
    screen=LIST;tab=page_index=shifted=symbols=prompt=0;choice=-1;
    memset(&networks,0,sizeof(networks));memset(&selected,0,sizeof(selected));
}
static void wifi_choose(void *self,void *sender,int n){
    (void)sender;
    if(self==wifi_group && wifi_visible)choice=n;
}
#define KEY(n) static void wifi_key_##n(void *s,void *v){wifi_choose(s,v,n);}
KEY(0) KEY(1) KEY(2) KEY(3) KEY(4) KEY(5) KEY(6) KEY(7) KEY(8) KEY(9)
KEY(10) KEY(11) KEY(12) KEY(13) KEY(14) KEY(15) KEY(16) KEY(17) KEY(18) KEY(19)
KEY(20) KEY(21) KEY(22) KEY(23) KEY(24) KEY(25) KEY(26) KEY(27) KEY(28) KEY(29)
KEY(30) KEY(31) KEY(32) KEY(33) KEY(34) KEY(35) KEY(36) KEY(37) KEY(38) KEY(39)
KEY(40) KEY(41) KEY(42) KEY(43) KEY(44) KEY(45) KEY(46) KEY(47) KEY(48) KEY(49)
KEY(50) KEY(51) KEY(52) KEY(53) KEY(54) KEY(55) KEY(56) KEY(57) KEY(58) KEY(59)
#undef KEY
static void (*const wifi_keys[])(void *,void *)={
    wifi_key_0,wifi_key_1,wifi_key_2,wifi_key_3,wifi_key_4,wifi_key_5,wifi_key_6,wifi_key_7,wifi_key_8,wifi_key_9,
    wifi_key_10,wifi_key_11,wifi_key_12,wifi_key_13,wifi_key_14,wifi_key_15,wifi_key_16,wifi_key_17,wifi_key_18,wifi_key_19,
    wifi_key_20,wifi_key_21,wifi_key_22,wifi_key_23,wifi_key_24,wifi_key_25,wifi_key_26,wifi_key_27,wifi_key_28,wifi_key_29,
    wifi_key_30,wifi_key_31,wifi_key_32,wifi_key_33,wifi_key_34,wifi_key_35,wifi_key_36,wifi_key_37,wifi_key_38,wifi_key_39,
    wifi_key_40,wifi_key_41,wifi_key_42,wifi_key_43,wifi_key_44,wifi_key_45,wifi_key_46,wifi_key_47,wifi_key_48,wifi_key_49,
    wifi_key_50,wifi_key_51,wifi_key_52,wifi_key_53,wifi_key_54,wifi_key_55,wifi_key_56,wifi_key_57,wifi_key_58,wifi_key_59,
};
#include "controls.inc"
static void button(int id,AcRect r,const char *label,uint32_t bg){
    make_hit(r,wifi_keys[id]);box(r,bg);
    make_text(panel,r,label,bg==gold?0xff101010:white);
}
static int working(void){
    return !strcmp(networks.state,"working")||!strcmp(networks.state,"scanning");
}
static const char *message(void){
    const char *s=networks.state;
    if(!strcmp(s,"scanning"))return "正在搜索网络";
    if(!strcmp(s,"working"))return "正在处理，请稍候";
    if(!strcmp(s,"busy"))return "相机或网络正在使用";
    if(!strcmp(s,"scanerror"))return "搜索失败，请重试";
    if(!strcmp(s,"invalid"))return "请检查密码";
    if(!strcmp(s,"saveerror"))return "保存失败";
    if(!strcmp(s,"joinerror"))return "连接失败，请检查密码";
    if(!strcmp(s,"restoreerror"))return "请检查相机热点";
    if(!strcmp(s,"offline"))return "网络服务未连接";
    if(!strcmp(s,"cancelled"))return "已取消";
    if(!strcmp(s,"hotspot")||!strcmp(networks.mode,"ap"))return "相机热点";
    if(!strcmp(networks.mode,"sta"))return networks.ip;
    return "未连接";
}
static void show_list(void){
    navigation("Wi-Fi");

    action_button(1,(AcRect){584,6,698,60},working()?"取消":"刷新",gray);
    for(int i=0;i<2;i++){
        int x=16+i*193;
        AcRect t={x,68,x+178,119};
        make_hit(t,wifi_keys[2+i]);make_text(panel,t,i?"已保存":"可用网络",tab==i?gold:muted);
        if(tab==i)box((AcRect){x+50,114,x+128,117},gold);
    }
    int total=0;
    for(int i=0;i<networks.count;i++)if(networks.rows[i].flags&(tab?SAVED:SEEN))total++;
    int pages=total?(total+2)/3:1;
    if(page_index>=pages)page_index=pages-1;
    char text[72];
    snprintf(text,sizeof(text),"%d / %d",page_index+1,pages);
    if(!strcmp(networks.mode,"sta")&&!working()&&strcmp(networks.state,"offline"))
        action_button(9,(AcRect){463,70,698,119},prompt==9?"确认断开 Wi-Fi":"恢复 Mimo 热点",prompt==9?gold:gray);
    else make_text(panel,(AcRect){452,68,698,119},text,0xffc4c4c4);
    memset(displayed,0,sizeof displayed);
    int k=0;
    for(int i=0;i<networks.count;i++){
        WifiRow row=networks.rows[i];
        if(!(row.flags&(tab?SAVED:SEEN)))continue;
        int slot=k++-page_index*3;
        if(slot<0||slot>=3)continue;
        displayed[slot]=row;
        int y=128+slot*68;
        AcRect r={16,y,696,y+62};
        make_hit(r,wifi_keys[4+slot]);box(r,0xff282828);
        void *name=make_text(panel,(AcRect){35,y,416,y+62},row.name,white);ew.text_alignment(name,0x11);
        if(row.flags&CURRENT)strcpy(text,"已连接");
        else if(row.flags&SAVED)strcpy(text,"已保存");
        else if(row.flags&PSK)strcpy(text,row.freq>=4900?"5 GHz":"2.4 GHz");
        else strcpy(text,"不支持");
        caption((AcRect){420,y,642,y+62},text,row.flags&CURRENT?active:muted,0x14);
        chevron(667,y+30,muted);
    }
    if(!total)make_text(panel,(AcRect){20,155,692,278},tab?"没有已保存的网络":"请刷新网络列表",white);
    if(page_index)action_button(7,(AcRect){16,338,150,394},"上一页",gray);
    if(page_index+1<pages)action_button(8,(AcRect){562,338,696,394},"下一页",gray);
    if(!strcmp(networks.mode,"off") && !working() && strcmp(networks.state,"offline"))
        button(9,(AcRect){158,338,554,394},prompt==9?"确认开启":"开启相机热点",gray);
    else make_text(panel,(AcRect){151,338,561,394},message(),0xffdddddd);
}
static void show_details(void){
    navigation(selected.name);
    char line[112];unsigned flags=selected.flags;
    if(selected.freq)snprintf(line,sizeof(line),"%s    %s    %d dBm",
        flags&CURRENT?networks.ip:"未连接",selected.freq>=4900?"5 GHz":"2.4 GHz",selected.db);
    else strcpy(line,"不在范围内");
    make_text(panel,(AcRect){8,66,704,124},line,white);
    if(flags&SAVED){
        button(11,(AcRect){16,134,350,200},flags&AUTO?"自动连接   开":"自动连接   关",flags&AUTO?gold:gray);
        button(12,(AcRect){362,134,696,200},flags&TRUST?"备份网络   开":"备份网络   关",flags&TRUST?gold:gray);
    }else{
        make_text(panel,(AcRect){18,135,694,198},flags&PSK?"连接成功后保存密码":"仅支持 WPA2 个人网络",gold);
    }
    const char *line2=message();
    if(!strcmp(line2,networks.ip)||!strcmp(networks.state,"hotspot")){
        line2=flags&CURRENT?"已连接":flags&SAVED?"已保存":flags&PSK?"输入密码后连接":"仅支持 WPA2 个人网络";
    }
    if(prompt==9)line2=flags&CURRENT?"断开并恢复相机热点？":"切换网络会断开当前连接";
    if(prompt==10)line2="仅删除已保存的网络？";
    if(prompt==12)line2="设为 NAS 备份网络？";
    make_text(panel,(AcRect){10,210,702,276},line2,0xffcecece);
    if(working()){button(13,(AcRect){150,297,562,382},"取消",gray);return;}
    if(flags&SAVED){
        button(10,(AcRect){16,294,195,380},prompt==10?"确认删除":"删除网络",gray);
        button(14,(AcRect){207,294,398,380},"新密码",gray);
    }
    const char *label=prompt==9?"确认":flags&CURRENT?"断开连接":"连接";
    button(9,(AcRect){flags&SAVED?410:172,294,flags&SAVED?696:540,380},label,gold);
}
static void update_mask(void){
    char label[72];
    if(editor>=0 && editor!=4)snprintf(label,sizeof label,"%s",password+ (strlen(password)>15?strlen(password)-15:0));
    else snprintf(label,sizeof label,"密码    %zu / 63",strlen(password));
    if(mask_label)ew.text_string(mask_label,string(label));
}
// The firmware font has no %, ^ or ~ glyph in this size.
static void key_symbol(int x,int y,char key){
    if(key=='%'){
        for(int i=0;i<11;i++)box((AcRect){x+8-2*i,y-12+i*2,x+12-2*i,y-8+i*2},white);
        box((AcRect){x-11,y-12,x-4,y-5},white);
        box((AcRect){x+4,y+5,x+11,y+12},white);
    }else if(key=='^'){
        for(int i=0;i<6;i++){
            box((AcRect){x-2-i*2,y-10+i*2,x+2-i*2,y-6+i*2},white);
            box((AcRect){x-2+i*2,y-10+i*2,x+2+i*2,y-6+i*2},white);
        }
    }else if(key=='~'){
        const int d[]={0,-2,-3,-3,-2,0,2,3,3,2,0};
        for(int i=0;i<11;i++)box((AcRect){x-11+i*2,y-2+d[i],x-8+i*2,y+2+d[i]},white);
    }
}

static void show_keys(void){
    button(0,(AcRect){10,6,112,60},"返回",gray);
    mask_label=make_text(panel,(AcRect){116,5,400,62},"密码",white);update_mask();
    button(16,(AcRect){400,6,530,60},"删除",gray);
    button(15,(AcRect){540,6,702,60},editor>=0?"确定":"连接",editor>=0||strlen(password)>=8?gold:gray);
    const char *keys=keyboard[symbols?2:shifted];
    for(int i=0;i<40;i++){
        int x=8+i%10*70,y=70+i/10*66;
        char label[2]={keys[i],0};
        int special=strchr("%^~",keys[i])!=NULL;
        button(20+i,(AcRect){x,y,x+65,y+61},special?"":label,gray);
        if(special)key_symbol(x+32,y+30,keys[i]);
    }
    button(17,(AcRect){8,336,212,394},shifted?"小写":"大写",gray);
    button(18,(AcRect){220,336,490,394},"空格",gray);
    button(19,(AcRect){498,336,702,394},symbols?"ABC":"#+=",gray);
}


#include "hub.inc"
#include "tools.inc"
#include "portrait.inc"
static void show_ssh(void){
    int w=portrait?400:712;
    int ready=!strcmp(networks.mode,"ssh")&&networks.count==1;
    int enabled=ready&&!strcmp(networks.state,"on");
    int online=ready&&strcmp(networks.ip,"-")&&strcmp(networks.state,"network");
    int missing=ready&&!strcmp(networks.state,"missing");
    navigation(enabled?"SSH 已开启":"SSH");
    if(!ready||working()){
        make_text(panel,(AcRect){0,135,w,265},"请稍候",muted);return;
    }
    if(!enabled){
        int mid=portrait?190:121;
        rounded((AcRect){w/2-41,mid-35,w/2+41,mid+35},gray);
        terminal(w/2,mid,white);
        const char *hint="在电脑上登录相机";
        if(missing)hint="相机未安装 SSH";
        else if(!strcmp(networks.state,"busy"))hint="相机正在使用，请稍后重试";
        else if(!strcmp(networks.state,"failed"))hint="开启失败，请重试";
        else if(!strcmp(networks.state,"occupied"))hint="端口 2222 已在使用";
        else if(!online)hint="请先连接 Wi-Fi";
        make_text(panel,(AcRect){6,mid+44,w-6,mid+100},hint,white);
        if(!missing){
            caption((AcRect){6,mid+97,w-6,mid+144},"仅限同一网络，30 分钟后自动关闭",muted,0x12);
            action_button(9,portrait?(AcRect){18,560,382,661}:(AcRect){105,288,607,378},online?"开启 SSH":"连接 Wi-Fi",gold);
        }
        return;
    }
    char line[96];
    WifiRow *r=networks.rows;
    snprintf(line,sizeof line,"剩余 %d 分钟",r->db);
    if(!portrait)caption((AcRect){506,0,698,68},line,active,0x14);
    else caption((AcRect){0,63,w,107},line,active,0x12);
    caption((AcRect){0,portrait?118:74,w,portrait?170:115},"在电脑终端输入",muted,0x12);
    snprintf(line,sizeof line,"ssh -p %d root@%s",r->freq,networks.ip);
    make_text(panel,(AcRect){6,portrait?173:118,w-6,portrait?246:173},line,white);
    int y=portrait?282:182;
    if(r->flags==1){
        caption((AcRect){0,y,w,y+40},"一次性密码    3 分钟内有效",muted,0x12);
        void *pin=make_text(panel,(AcRect){0,y+38,w,y+102},r->name,gold);
        ew.text_font(pin,ew.load_resource(ew.large_font,ew.font_class));
    }else caption((AcRect){8,y,w-8,y+84},r->flags?"密码已失效，可用密钥登录":"仅支持密钥登录",muted,0x12);
    if(r->flags)action_button(13,portrait?(AcRect){16,451,384,542}:(AcRect){28,297,346,378},r->flags==1?"换密码":"生成密码",gray);
    action_button(9,portrait?(AcRect){16,556,384,647}:r->flags?(AcRect){366,297,684,378}:(AcRect){134,297,578,378},prompt==10?"确认关闭":"关闭 SSH",gray);
}
static void paint_wifi(void){
    if(wifi_group)ew.remove(panel,wifi_group);
    mask_label=NULL;
    void *base=panel;
    wifi_group=ew.new_object(ew.group_class,NULL);
    panel=wifi_group;
    AcRect bounds=portrait?(AcRect){0,0,400,712}:(AcRect){0,0,712,400};
    ew.bounds(panel,bounds);box(bounds,dark);
    if(wifi_visible==4)show_hub();
    else if(portrait&&screen!=SSH_VIEW)portrait_wifi();
    else if(screen==LIST)show_list();
    else if(screen==DETAIL)show_details();
    else if(screen==SSH_VIEW)show_ssh();
    else if(screen==KEYS)show_keys();else show_tools();
    panel=base;ew.add(base,wifi_group,0);
    wifi_dirty=0;
}
static void wifi_input(int n){
    wifi_dirty=1;
    if(wifi_visible==4){hub_input(n);return;}
    if(n==0&&(screen==LIST||screen==SSH_VIEW)){enter_hub();return;}
    if(screen==SSH_VIEW){

        if(n==13&&!strcmp(networks.state,"on")&&networks.rows[0].flags){ssh_request(2);prompt=0;return;}
        if(n!=9||strcmp(networks.mode,"ssh")||working())return;
        if(strcmp(networks.state,"on")){
            if(!strcmp(networks.ip,"-")||!strcmp(networks.state,"network")){
                memset(&networks,0,sizeof networks);screen=LIST;wifi_visible=1;wifi_request("scan","","");
            }else ssh_request(1);
            prompt=0;return;
        }
        if(prompt!=10||ew.ticks()-prompt_start>=8000){prompt=10;prompt_start=ew.ticks();return;}
        if(ew.ticks()-prompt_start>=400 && ssh_request(0))prompt=0;
        return;
    }

    if(wifi_visible==2 && screen!=KEYS){tool_input(n);return;}
    if(n==0){
        if(editor>=0){screen=FORM;editor=-1;clear_password();return;}
        prompt=0;clear_password();
        if(screen==LIST)close_pending=1;
        else screen=screen==KEYS?DETAIL:LIST;
        return;
    }
    if(screen==KEYS){
        size_t len=strlen(password);
        if(n==15){
            if(editor>=0){strcpy(fields[editor],password);editor=-1;screen=FORM;clear_password();return;}
            if(len>=8&&wifi_request("join",selected.name,password)){clear_password();screen=DETAIL;}
        }else if(n==17){shifted=!shifted;symbols=0;}
        else if(n==19)symbols=!symbols;
        else{
            if(n==16&&len)password[len-1]=0;
            if(len<63 && (n==18 || (n>=20&&n<60)))
                password[len]=n==18?' ':keyboard[symbols?2:shifted][n-20];
            update_mask();wifi_dirty=(len<8)!=(strlen(password)<8);
        }
        return;
    }
    if(n==1||n==13){wifi_request(working()?"cancel":"scan","","");return;}
    if(screen==LIST){
        if(n==9&&!working()){
            if(prompt!=9){prompt=9;prompt_start=ew.ticks();return;}
            if(ew.ticks()-prompt_start>=400&&ew.ticks()-prompt_start<8000){
                prompt=0;wifi_request("ap","","");
            }
            return;
        }
        prompt=0;
        if(n==2||n==3){tab=n-2;page_index=0;}
        if(n==7&&page_index)page_index--;
        if(n==8)page_index++;
        if(n>=4&&n<=6&&displayed[n-4].name[0]){
            selected=displayed[n-4];screen=DETAIL;prompt=0;
        }
        return;
    }
    if(working())return;
    unsigned f=selected.flags;
    if(n==14 || (n==9 && !(f&CURRENT) && !(f&HAS_KEY))){
        if(!(f&(PSK|SAVED)))return;
        clear_password();shifted=symbols=prompt=0;screen=KEYS;return;
    }
    if((n==9||n==10||(n==12&&!(f&TRUST)))&&prompt!=n){
        prompt=n;prompt_start=ew.ticks();return;
    }
    prompt=0;
    if(n==9)wifi_request(f&CURRENT?"ap":"join",selected.name,"");
    if(n==10&&wifi_request("forget",selected.name,""))screen=LIST;
    if(n==11)wifi_request(f&AUTO?"manual":"auto",selected.name,"");
    if(n==12)wifi_request(f&TRUST?"deny":"allow",selected.name,"");
}
static void wifi_tick(int32_t *changed){
    if(choice>=0){int n=choice;choice=-1;wifi_input(n);}
    if(!wifi_visible){if(changed)*changed=1;return;}
    if(screen==HUB&&((shown_job&255)!=(ac_status.job&255)||shown_op!=ac_status.operation))wifi_dirty=1;
    if(prompt&&ew.ticks()-prompt_start>8000){prompt=0;wifi_dirty=1;}
    static uint32_t last;
    if(!wifi_dirty && ew.ticks()-last<120)return;
    if(screen==HUB&&shown_job!=ac_status.job)wifi_dirty=1;
    last=ew.ticks();
    WifiList next;
    if(wifi_snapshot(&next) &&
       (!strcmp(next.state,"offline")||
        (wifi_visible==4?!strcmp(next.mode,"hub"):wifi_visible==3?!strcmp(next.mode,"ssh"):wifi_visible==2?!strcmp(next.mode,"nas"):strcmp(next.mode,"nas")&&strcmp(next.mode,"ssh")&&strcmp(next.mode,"hub"))) &&
       memcmp(&next,&networks,sizeof next)){
        // Keep hit targets alive while the RSSI fluctuates.
        for(int i=0;i<next.count && i<networks.count;i++)
            if(wifi_visible==1 && !strcmp(next.rows[i].name,networks.rows[i].name) &&
               next.rows[i].db-networks.rows[i].db<3 && networks.rows[i].db-next.rows[i].db<3)
                next.rows[i].db=networks.rows[i].db;
        if(!wifi_dirty && !memcmp(&next,&networks,sizeof next))return;
        networks=next;
        if(screen==FORM&&!strcmp(next.mode,"nas")){
            if(!strcmp(next.state,"accepted")){await_setup=1;section=TARGET;enter_hub();}
            else if(!form_ready&&next.count>=4){
                for(int i=0;i<4;i++)if(strcmp(next.rows[i].name,"-"))strcpy(fields[i],next.rows[i].name);
                if(!fields[2][0])strcpy(fields[2],"Action5Pro");
                form_ready=1;
            }
        }
        if(screen==DETAIL&&section==TARGET&&!strcmp(next.mode,"sta")&&!strcmp(next.state,"connected")){
            enter_hub();
        }
        if(screen==DETAIL){
            for(int i=0;i<next.count;i++)if(!strcmp(selected.name,next.rows[i].name)){selected=next.rows[i];break;}
        }
        if(screen!=KEYS)wifi_dirty=1;
    }
    if(wifi_dirty&&!close_pending){paint_wifi();if(changed)*changed=1;}
}
