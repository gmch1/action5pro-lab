// Extend the same CoreOutline that lays out the camera buttons and storage.
// Only the page count changes. The vendor button array remains untouched.
enum { CTRL_DOTS=0x310, CTRL_INDEX=0x41c, CTRL_SNAP=0x5e0, CTRL_OFFSET=0x4a0, CTRL_END_SLOT=0x550, CTRL_OUTLINE=0x428, CTRL_STORAGE=0xb30, CTRL_PAGES=0x8e64 };
static void *device_page,*owner,*labels[7];
static int device_page_action,device_page_width;
static unsigned last_flags,last_op;
static uint64_t last_job;
static void device_page_wifi(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=2;}
static void device_page_ssh(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=3;}
static void device_page_backup(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=4;}
// The hit area covers the full card, including the rounded corners.
static void card(AcRect r,uint32_t color){
    static const int inset[]={12,8,6,4,3,2,1,0};
    int top=r.y1,bottom=r.y2;
    for(int i=0;i<7;i++){
        box((AcRect){r.x1+inset[i],top+2*i,r.x2-inset[i],top+2*i+2},color);
        box((AcRect){r.x1+inset[i],bottom-2*i-2,r.x2-inset[i],bottom-2*i},color);
    }
    box((AcRect){r.x1,top+14,r.x2,bottom-14},color);
}
static int progress_y;
static void draw_device_page(int w,int h){
    void *base=panel;panel=device_page;
    int gap=14,row=(h-gap)*42/100,mid=w/2;
    void (*slots[])(void *,void *)={device_page_wifi,device_page_ssh};
    for(int i=0;i<2;i++){
        int left=i?mid+gap/2:0,right=i?w:mid-gap/2;
        AcRect r={left,0,right,row};
        make_hit(r,slots[i]);card(r,0xff202020);
        make_text(device_page,(AcRect){left,4,right,row/2+6},i?"SSH":"Wi-Fi",white);
        labels[i+3]=make_text(device_page,(AcRect){left,row/2-4,right,row-6},"检查中",0xffcecece);
    }
    int y=row+gap,m=(y+h)/2;
    AcRect r={0,y,w,h};
    make_hit(r,device_page_backup);card(r,0xff292929);
    labels[2]=make_text(device_page,(AcRect){8,y+3,w-8,m},"备份",gold);
    labels[5]=make_text(device_page,(AcRect){8,m-6,w-8,h-22},"检查中",0xffcecece);
    progress_y=h-16;
    labels[6]=box((AcRect){22,progress_y,23,progress_y+4},gold);
    ew.bounds(labels[6],(AcRect){22,progress_y,22,progress_y+4});
    panel=base;
}
static void update_cards(WifiRow *row,unsigned phase){
    unsigned f=row->flags;
    int p=row->db;
    const uint32_t green=0xff87dc72,dim=0xffcecece;
    ew.text_color(labels[3],f&WLAN_ON?green:dim);
    ew.text_color(labels[4],f&SSH_ON?green:dim);
    ew.text_string(labels[3],string(f&WLAN_ON?"已连接":f&AP_ON?"相机热点":"未连接"));
    ew.text_string(labels[4],string(f&SSH_ON?"已开启":"已关闭"));
    char line[112],detail[160];
    const char *title="立即备份",*status=backup_status(line,sizeof line,phase,row->freq,f&HAS_NAS);
    int pct=0;
    if(running(phase)){
        title=phase==COUNTDOWN||phase==POWERDOWN?"点击取消":transferring(phase)?"点击暂停":"请稍候";
        if(transferring(phase)){
            pct=(shown_job>>8)&255;
            if(phase==UPLOAD&&strstr(row->name," MB/s")){
                snprintf(detail,sizeof detail,"%.72s   %.20s",status,row->name);status=detail;
            }
        }
    }else if(!shown_op&&phase!=OFFLINE){
        if(!can_start(f,p)){
            title=f&HAS_NAS?"连接 Wi-Fi":"设置备份";
            status=!(f&WLAN_ON)?"先连接 NAS 所在的网络":p&NEED_TRUST?"允许当前网络备份":"选择保存位置";
        }else if(paused_phase(phase))title="继续备份";
        else if(row->freq==0&&(phase==IDLE||phase==EMPTY||phase==PREVIOUS||phase==VERIFIED)){
            title="检查并备份";status=phase==VERIFIED?"已全部备份":"没有新文件";
        }
    }
    ew.text_string(labels[2],string(title));
    ew.text_string(labels[5],string(status));
    ew.bounds(labels[6],(AcRect){22,progress_y,22+(device_page_width-44)*pct/100,progress_y+4});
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
    if(f!=last_flags||last_job!=ac_status.job||last_op!=ac_status.operation||memcmp(&next.rows[0],&networks.rows[0],sizeof(WifiRow))){
        last_flags=f;shown_job=last_job=ac_status.job;shown_op=last_op=ac_status.operation;
        update_cards(&next.rows[0],phase);
        if(changed)*changed=1;
    }
    networks=next;
    if(int_at(control,CTRL_INDEX)!=1)device_page_action=0;
    if(device_page_action){
        int action=device_page_action;device_page_action=0;
        if(running(phase)){if(action==4)hub_input(1);return;}
        if(action==4&&can_start(f,next.rows[0].db)){hub_input(4);return;}
        if(action==3&&!(f&WLAN_ON)&&!(f&SSH_ON))action=2;
        pending_parent=control;show_panel();pending_parent=NULL;
        if(panel){networks=next;hub_input(action);wifi_dirty=1;paint_wifi();ac_status.entries++;}
        if(changed)*changed=1;
    }
}
