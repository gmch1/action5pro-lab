// Portrait shares the same action IDs, commands and confirmation rules.
static void portrait_header(const char *title){
    button(0,(AcRect){10,8,108,66},"返回",gray);
    make_text(panel,(AcRect){111,6,395,68},title,white);
}
static void portrait_list(void){
    button(0,(AcRect){10,8,108,66},"返回",gray);
    make_text(panel,(AcRect){120,8,250,66},"Wi-Fi",white);
    button(1,(AcRect){262,8,390,66},working()?"取消":"刷新",gold);
    button(2,(AcRect){10,85,194,148},"可用网络",tab?gray:gold);
    button(3,(AcRect){206,85,390,148},"已保存",tab?gold:gray);
    int total=0;
    for(int i=0;i<networks.count;i++)if(networks.rows[i].flags&(tab?SAVED:SEEN))total++;
    int pages=total?(total+2)/3:1;
    if(page_index>=pages)page_index=pages-1;
    int k=0;
    memset(displayed,0,sizeof displayed);
    for(int i=0;i<networks.count;i++){
        WifiRow r=networks.rows[i];
        if(!(r.flags&(tab?SAVED:SEEN)))continue;
        int j=k++-page_index*3;
        if(j<0||j>=3)continue;
        displayed[j]=r;
        int y=164+j*109;
        AcRect row={10,y,390,y+99};
        make_hit(row,wifi_keys[4+j]);box(row,0xff272727);
        make_text(panel,(AcRect){14,y,386,y+52},r.name,white);
        make_text(panel,(AcRect){14,y+48,386,y+98},r.flags&CURRENT?"已连接":r.flags&SAVED?"已保存":!(r.flags&PSK)?"不支持":r.freq>=4900?"5 GHz":"2.4 GHz",gold);
    }
    make_text(panel,(AcRect){10,497,390,549},message(),white);
    if(!working()&&(!strcmp(networks.mode,"sta")||!strcmp(networks.mode,"off")))button(9,(AcRect){10,550,390,610},prompt==9?"确认断开 Wi-Fi":"恢复 Mimo 热点",prompt==9?gold:gray);
    button(7,(AcRect){10,629,193,699},"上一页",gray);
    button(8,(AcRect){206,629,390,699},"下一页",gray);
}
static void portrait_wifi(void){
    if(screen==LIST){portrait_list();return;}
    if(screen==DETAIL){
        portrait_header("Wi-Fi");
        make_text(panel,(AcRect){6,100,394,172},selected.name,white);
        unsigned f=selected.flags;
        make_text(panel,(AcRect){6,175,394,245},prompt==9?"切换网络？":prompt==12?"允许备份？":prompt==10?"确认删除？":message(),gold);
        if(working()){button(13,(AcRect){12,579,388,664},"取消",gray);return;}
        if(f&SAVED){
            button(11,(AcRect){12,265,388,339},f&AUTO?"自动连接   开":"自动连接   关",gray);
            button(12,(AcRect){12,352,388,426},f&TRUST?"备份网络   开":"备份网络   关",gray);
            button(10,(AcRect){12,450,195,536},prompt==10?"确认删除":"删除网络",gray);
            button(14,(AcRect){204,450,388,536},"新密码",gray);
        }
        button(9,(AcRect){12,579,388,664},prompt==9?"确认":f&CURRENT?"断开连接":"连接",gold);
    }else if(screen==KEYS){
        button(0,(AcRect){8,5,110,62},"返回",gray);
        button(16,(AcRect){120,5,230,62},"删除",gray);
        button(15,(AcRect){240,5,392,62},editor>=0?"确定":"连接",gold);
        mask_label=make_text(panel,(AcRect){8,66,392,126},"密码",white);update_mask();
        for(int i=0;i<40;i++){
            int x=6+i%5*78,y=130+i/5*62;
            char k[2]={keyboard[symbols?2:shifted][i],0};
            int special=strchr("%^~",k[0])!=NULL;
            button(i+20,(AcRect){x,y,x+73,y+57},special?"":k,gray);
            if(special)key_symbol(x+36,y+28,k[0]);
        }
        button(17,(AcRect){6,632,130,700},shifted?"小写":"大写",gray);
        button(18,(AcRect){138,632,262,700},"空格",gray);
        button(19,(AcRect){270,632,394,700},symbols?"ABC":"#+=",gray);
    }else if(screen==FORM){
        button(0,(AcRect){10,8,108,66},"返回",gray);make_text(panel,(AcRect){116,8,390,66},!strcmp(networks.state,"invalid")?"请检查输入":"SMB",white);
        for(int i=0;i<5;i++){
            int y=78+i*105;
            make_text(panel,(AcRect){10,y,390,y+44},names[i],white);
            button(2+i,(AcRect){10,y+44,390,y+102},i==4?(fields[i][0]?"已输入":"输入密码"):fields[i][0]?fields[i]:"点击输入",gray);
        }
        button(1,(AcRect){10,624,390,698},"保存",gold);
    }
}
