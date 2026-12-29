// This overlay reuses the EW keyboard and worker. No network I/O on the UI thread.
static const char *names[]={"NAS IP","Share","目录","User","密码"};
static char selected_id[64];
// Fit long DJI filenames without splitting multibyte characters.
static const char *tail_name(const char *s,size_t n){
    if(strlen(s)<=n)return s;
    s+=strlen(s)-n;
    while((*s&0xc0)==0x80)s++;
    return s;
}
static void leave_tools(void){
    if(wifi_group)ew.remove(panel,wifi_group);
    wifi_reset();history_changed=1;
}
static void show_tools(void){
    char line[96];
    int ready=!strcmp(networks.mode,"nas") && networks.count>=5;
    if(screen==FORM){
        heading("NAS 设置");
        for(int i=0;i<5;i++){
            int y=70+64*i;
            make_text(panel,(AcRect){12,y,178,y+56},names[i],white);
            button(2+i,(AcRect){180,y,696,y+56},i==4?(fields[i][0]?"已输入":"输入密码"):fields[i][0]?fields[i]:"点击输入",gray);
        }
        button(1,(AcRect){560,6,698,60},"保存",gold);
        return;
    }
    if(screen==FILES){
        if(ready&&media_page>0&&media_page*3>=atoi(networks.ip))media_page=last_media=0;
        heading("选择素材");
        for(int i=0;i<3&&ready&&6+2*i<networks.count;i++){
            WifiRow r=networks.rows[5+2*i];
            if(r.flags>3||r.db!=media_page)break;
            int y=74+84*i;
            make_hit((AcRect){10,y,531,y+72},wifi_keys[2+i]);
            if(!r.freq)strcpy(line,"< 1 MB");else snprintf(line,sizeof line,"%d MB",r.freq);
            if(strlen(r.name)>22){
                char head[24]={0};
                size_t n=18;
                while(n&&(r.name[n]&0xc0)==0x80)n--;
                memcpy(head,r.name,n);
                make_text(panel,(AcRect){10,y,380,y+36},head,0xffbbbbbb);
                make_text(panel,(AcRect){10,y+36,380,y+72},tail_name(r.name+n,22),white);
            }else make_text(panel,(AcRect){10,y,380,y+72},r.name,white);
            make_text(panel,(AcRect){380,y,530,y+36},line,0xffbbbbbb);
            make_text(panel,(AcRect){380,y+36,530,y+72},r.flags==1?"已核验":r.flags==3?"不同":"待备份",r.flags==1?0xff87dc72:gold);
            AcRect cell={532,y,696,y+72};
            int confirm_file=tool_prompt==2+i&&!strcmp(selected_id,networks.rows[6+2*i].name);
            make_hit(cell,wifi_keys[2+i]);box(cell,confirm_file?gold:gray);
            make_text(panel,cell,confirm_file?"确认备份":"备份",confirm_file?dark:white);
        }
        button(6,(AcRect){14,334,200,392},"上一页",gray);
        button(7,(AcRect){512,334,698,392},"下一页",gray);
        snprintf(line,sizeof line,"%d / %d",media_page+1,ready?(atoi(networks.ip)+2)/3:0);
        make_text(panel,(AcRect){201,334,510,392},ready&&atoi(networks.ip)?line:"暂无素材",white);
        return;
    }
    heading("备份管理");
    button(1,(AcRect){544,6,698,60},"扫码设置",gold);
    const char *actions[]={"NAS 设置","备份素材","检查文件","网络测速","搜索 NAS","检测连接"};
    for(int i=0;i<6;i++){
        int x=18+(i%2)*344,y=78+i/2*80;
        button(i+2,(AcRect){x,y,x+332,y+70},actions[i],gray);
    }
    const char *hint=ready?(strcmp(networks.rows[0].name,"-")?"检查文件不会删除原片":"先连接 Wi-Fi，再设置 NAS"):"正在连接";
    if(ready&&working())hint="正在处理";
    else if(ready&&!strcmp(networks.state,"speed")){
        int n=networks.rows[4].freq;
        snprintf(line,sizeof line,"NAS    %d.%d MB/s",n/10,n%10);hint=line;
    }else if(ready&&!strcmp(networks.state,"discover")){
        hint="没找到 NAS，请输入 IP";
        for(int i=5;i<networks.count;i++)if(networks.rows[i].flags==10){hint=networks.rows[i].name;break;}
    }else if(ready&&!strcmp(networks.state,"invalid"))hint="请检查输入";
    else if(ready&&strcmp(networks.state,"idle"))hint="请检查网络和设置";
    make_text(panel,(AcRect){12,322,700,392},hint,gold);
}
static void tool_input(int n){
    if(n==0){
        if(screen==TOOLS)leave_tools();
        else{screen=TOOLS;tool_prompt=-1;clear_password();}
        return;
    }
    if(screen==FORM){
        if(n==1){
            if(tools_request("setup","",fields)){reset_fields();screen=TOOLS;}
        }else if(n>=2&&n<=6){
            editor=n-2;clear_password();strcpy(password,fields[editor]);shifted=symbols=0;screen=KEYS;
        }
        return;
    }
    if(screen==FILES){
        if(n>=2&&n<=4&&6+2*(n-2)<networks.count){
            WifiRow row=networks.rows[5+2*(n-2)];
            if(row.db!=media_page||row.flags>3)return;
            const char *key=networks.rows[6+2*(n-2)].name;
            if(tool_prompt!=n||strcmp(key,selected_id)){strcpy(selected_id,key);tool_prompt=n;prompt_start=ew.ticks();return;}
            if(ew.ticks()-prompt_start>=400&&ew.ticks()-prompt_start<8000)
                tools_request("one",selected_id,NULL);
        }
        if(n==6&&media_page>0)media_page--;
        if(n==7&&(media_page+1)*3<atoi(networks.ip))media_page++;
        last_media=media_page;
        tool_prompt=-1;return;
    }
    if(n==1||n==4||n==7){leave_tools();ac_status.operation=n==1?4:n==4?9:6;return;}
    if(strcmp(networks.mode,"nas")||networks.count<5)return;
    if(n==2){
        reset_fields();
        for(int i=0;i<4;i++)if(strcmp(networks.rows[i].name,"-"))strcpy(fields[i],networks.rows[i].name);
        for(int i=5;i<networks.count;i++)if(networks.rows[i].flags==10&&!fields[0][0])strcpy(fields[0],networks.rows[i].name);
        screen=FORM;
    }
    if(n==3){screen=FILES;media_page=last_media;}
    if(n==5||n==6)tools_request(n==5?"speed":"discover","",NULL);
}
