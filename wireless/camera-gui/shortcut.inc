// Extend the same CoreOutline that lays out the camera buttons and storage.
// Only the page count changes. The vendor button array remains untouched.
enum { CTRL_DOTS=0x310, CTRL_INDEX=0x41c, CTRL_SNAP=0x5e0, CTRL_OUTLINE=0x428, CTRL_STORAGE=0xb30, CTRL_PAGES=0x8e64 };
static void *third,*owner,*labels[7];
static int third_action,third_width;
static unsigned last_flags,last_op;
static uint64_t last_job;
static void third_settings(void *self,void *sender){(void)sender;if(self==third)third_action=1;}
static void third_wifi(void *self,void *sender){(void)sender;if(self==third)third_action=2;}
static void third_ssh(void *self,void *sender){(void)sender;if(self==third)third_action=3;}
static void third_backup(void *self,void *sender){(void)sender;if(self==third)third_action=4;}
static void draw_third(int w,int h){
    void *base=panel;panel=third;
    int gap=10,row=(h-2*gap)/3;
    const char *names[]={"连接 Wi-Fi","SSH","备份"};
    void (*slots[])(void *,void *)={third_wifi,third_ssh,third_backup};
    for(int i=0;i<3;i++){
        int y=i*(row+gap),right=i==2?w-114:w;
        AcRect r={0,y,right,y+row};
        make_hit(r,slots[i]);box(r,0xff252525);

        int top=y;
        if(i==2&&w<500)top+=row/2;
        labels[i]=make_text(third,(AcRect){0,y,top==y?158:right,top==y?y+row:top},names[i],i==2?gold:white);
        int end=i==2?right:right-40;
        labels[i+3]=make_text(third,(AcRect){top!=y?0:i==2?158:end-176,top,end,y+row},"检查中",0xffcecece);
        if(i<2){
            int x=right-32,m=y+row/2;
            for(int j=0;j<6;j++){
                box((AcRect){x-j*2,m+j*2-1,x+4-j*2,m+j*2+3},0xff929292);
                box((AcRect){x-j*2,m-j*2-1,x+4-j*2,m-j*2+3},0xff929292);
            }
        }
        if(i==2){
            r=(AcRect){right+gap,y,w,y+row};
            make_hit(r,third_settings);box(r,gray);
            labels[6]=make_text(third,r,"设置",white);
        }
    }
    panel=base;
}
static void set_pages(void *control,int count){
    memcpy((char *)control+CTRL_PAGES,&count,sizeof count);
    ew.dots((char *)control+CTRL_DOTS,count);
}
static void shortcut_tick(void *control,int32_t *changed){
    AcRect r=control?bounds_of((char *)control+CTRL_OUTLINE):(AcRect){0};
    int w=r.x2-r.x1,h=r.y2-r.y1;
    if(third&&(owner!=control||w!=third_width)){
        if(pointer_at(third,VIEW_PARENT)==owner)ew.remove(owner,third);
        if(int_at(owner,CTRL_PAGES)==3)set_pages(owner,2);
        ew.unlock(third);ew.unlock(owner);third=owner=NULL;third_action=0;
        if(!panel)wifi_reset();
        if(changed)*changed=1;
    }
    if(!control||settings||panel){third_action=0;return;}
    if(!third){
        if(int_at(control,CTRL_PAGES)!=2||w<300||h<240||w>712||h>712)return;
        AcRect storage=bounds_of((char *)control+CTRL_STORAGE);
        if(storage.x2-storage.x1!=w||storage.y2-storage.y1!=h)return;
        owner=control;ew.lock(owner);third_width=w;
        third=ew.new_object(ew.group_class,NULL);ew.lock(third);
        ew.bounds(third,(AcRect){0,0,w,h});ew.embedded(third,1);
        draw_third(w,h);ew.add(owner,third,0);
        last_flags=~0u;
        if(changed)*changed=1;
    }
    if(int_at(control,CTRL_PAGES)==2){
        // OnPageSizeChanged clamps the offset to storage after every snap.
        int index=int_at(control,CTRL_INDEX),step=int_at(control,CTRL_SNAP);
        set_pages(control,3);
        if(index==2&&step>=w&&step<=w+100){
            ew.scroll_outline((char *)control+CTRL_OUTLINE,(AcPoint){-2*step,0});
            if(changed)*changed=1;
        }
    }
    wifi_visible=4;
    WifiList next;
    if(!wifi_snapshot(&next)||strcmp(next.mode,"hub")||next.count!=1){
        third_action=0;
        if(last_flags!=~0u){
            last_flags=~0u;
            for(int i=3;i<=5;i++)ew.text_string(labels[i],string("检查中"));
            if(changed)*changed=1;
        }
        return;
    }
    unsigned f=next.rows[0].flags,phase=ac_status.job&255;
    if(f!=last_flags||last_job!=ac_status.job||last_op!=ac_status.operation||next.rows[0].freq!=networks.rows[0].freq){
        last_flags=f;shown_job=last_job=ac_status.job;shown_op=last_op=ac_status.operation;
        char line[80];
        const uint32_t green=0xff87dc72,dim=0xffcecece;
        ew.text_color(labels[3],f&WLAN_ON?green:dim);
        ew.text_color(labels[4],f&SSH_ON?green:dim);
        ew.text_color(labels[5],phase==VERIFIED&&next.rows[0].freq==0?green:dim);
        ew.text_string(labels[3],string(f&WLAN_ON?"已连接":f&AP_ON?"相机热点":"未连接"));
        ew.text_string(labels[4],string(f&SSH_ON?"已开启":"已关闭"));
        ew.text_string(labels[2],string(paused_phase(phase)?"继续备份":"备份"));
        ew.text_string(labels[5],string(backup_status(line,sizeof line,phase,next.rows[0].freq,f&HAS_NAS)));
        ew.text_string(labels[6],string(phase==COUNTDOWN||phase==POWERDOWN?"取消":transferring(phase)?"暂停":running(phase)?"请稍候":"设置"));
        if(changed)*changed=1;
    }
    networks=next;
    if(int_at(control,CTRL_INDEX)!=2)third_action=0;
    if(third_action){
        int action=third_action;third_action=0;
        if(running(phase)||(action==4&&(f&HAS_NAS))){hub_input(action);return;}
        pending_parent=control;show_panel();pending_parent=NULL;
        if(panel){networks=next;hub_input(action);wifi_dirty=1;ac_status.entries++;}
        if(changed)*changed=1;
    }
}
