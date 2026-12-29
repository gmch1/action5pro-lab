// Extend the same CoreOutline that lays out the camera buttons and storage.
// Only the page count changes. The vendor button array remains untouched.
enum { CTRL_DOTS=0x310, CTRL_INDEX=0x41c, CTRL_SNAP=0x5e0, CTRL_OFFSET=0x4a0, CTRL_END_SLOT=0x550, CTRL_OUTLINE=0x428, CTRL_STORAGE=0xb30, CTRL_PAGES=0x8e64 };
static void *device_page,*owner,*labels[7];
static int device_page_action,device_page_width;
static unsigned last_flags,last_op;
static uint64_t last_job;
static void device_page_settings(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=1;}
static void device_page_wifi(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=2;}
static void device_page_ssh(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=3;}
static void device_page_backup(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=4;}
static void draw_device_page(int w,int h){
    void *base=panel;panel=device_page;
    int gap=10,row=(h-2*gap)/3;
    const char *names[]={"连接 Wi-Fi","SSH","备份"};
    void (*slots[])(void *,void *)={device_page_wifi,device_page_ssh,device_page_backup};
    for(int i=0;i<3;i++){
        int y=i*(row+gap),right=i==2?w-114:w;
        AcRect r={0,y,right,y+row};
        make_hit(r,slots[i]);box(r,0xff252525);

        int top=y;
        if(i==2&&w<500)top+=row/2;
        labels[i]=make_text(device_page,(AcRect){0,y,top==y?158:right,top==y?y+row:top},names[i],i==2?gold:white);
        int end=i==2?right:right-40;
        labels[i+3]=make_text(device_page,(AcRect){top!=y?0:i==2?158:end-176,top,end,y+row},"检查中",0xffcecece);
        if(i<2){
            int x=right-32,m=y+row/2;
            for(int j=0;j<6;j++){
                box((AcRect){x-j*2,m+j*2-1,x+4-j*2,m+j*2+3},0xff929292);
                box((AcRect){x-j*2,m-j*2-1,x+4-j*2,m-j*2+3},0xff929292);
            }
        }
        if(i==2){
            r=(AcRect){right+gap,y,w,y+row};
            make_hit(r,device_page_settings);box(r,gray);
            labels[6]=make_text(device_page,r,"设置",white);
        }
    }
    panel=base;
}
static void set_pages(void *control,int count){
    memcpy((char *)control+CTRL_PAGES,&count,sizeof count);
    ew.dots((char *)control+CTRL_DOTS,count);
}
// The stock end-of-slide slot also rebuilds a two-page layout, briefly
// displaying page 2 when page 3 settles. Keep the native gesture physics
// and only update the current dot at the end of the gesture.
static void snap_dot(void *self,void *sender){
    if(self!=owner){ew.native_snap(self,sender);return;}
    int step=int_at(self,CTRL_SNAP);
    if(step<device_page_width||step>device_page_width+100)return;
    int64_t distance=-(int64_t)int_at(self,CTRL_OFFSET);
    int index=distance<=0?0:distance>=2*step?2:(int)((distance+step/2)/step);
    ew.current_dot((char *)self+CTRL_DOTS,index);
}
static int swap_snap(void *page,void (*from)(void *,void *),void (*to)(void *,void *)){
    AcSlot slot;
    memcpy(&slot,(char *)page+CTRL_END_SLOT,sizeof slot);
    if(slot.object!=page||slot.method!=from)return 0;
    slot.method=to;
    memcpy((char *)page+CTRL_END_SLOT,&slot,sizeof slot);
    return 1;
}
static void shortcut_tick(void *control,int32_t *changed){
    AcRect r=control?bounds_of((char *)control+CTRL_OUTLINE):(AcRect){0};
    int w=r.x2-r.x1,h=r.y2-r.y1;
    if(device_page&&(owner!=control||w!=device_page_width)){
        swap_snap(owner,snap_dot,ew.native_snap);
        if(pointer_at(device_page,VIEW_PARENT)==owner)ew.remove(owner,device_page);
        if(int_at(owner,CTRL_PAGES)==3)set_pages(owner,2);
        ew.unlock(device_page);ew.unlock(owner);device_page=owner=NULL;device_page_action=0;
        if(!panel)wifi_reset();
        if(changed)*changed=1;
    }
    if(!control||settings||panel){device_page_action=0;return;}
    if(!device_page){
        if(int_at(control,CTRL_PAGES)!=2||w<300||h<240||w>712||h>712)return;
        AcRect storage=bounds_of((char *)control+CTRL_STORAGE);
        if(storage.x2-storage.x1!=w||storage.y2-storage.y1!=h)return;
        if(pointer_at((char *)control+CTRL_STORAGE,VIEW_PARENT)!=control||
           !swap_snap(control,ew.native_snap,snap_dot))return;
        owner=control;ew.lock(owner);device_page_width=w;
        device_page=ew.new_object(ew.group_class,NULL);ew.lock(device_page);
        ew.bounds(device_page,(AcRect){0,0,w,h});ew.embedded(device_page,1);
        draw_device_page(w,h);
        ew.add_behind(owner,device_page,(char *)control+CTRL_STORAGE);
        last_flags=~0u;
        if(changed)*changed=1;
    }
    if(int_at(control,CTRL_PAGES)==2)set_pages(control,3);
    wifi_visible=4;
    WifiList next;
    if(!wifi_snapshot(&next)||strcmp(next.mode,"hub")||next.count!=1){
        device_page_action=0;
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
    if(int_at(control,CTRL_INDEX)!=1)device_page_action=0;
    if(device_page_action){
        int action=device_page_action;device_page_action=0;
        if(running(phase)||(action==4&&(f&HAS_NAS))){hub_input(action);return;}
        pending_parent=control;show_panel();pending_parent=NULL;
        if(panel){networks=next;hub_input(action);wifi_dirty=1;ac_status.entries++;}
        if(changed)*changed=1;
    }
}
