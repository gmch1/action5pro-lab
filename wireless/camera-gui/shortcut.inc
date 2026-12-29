// Extend the same CoreOutline that lays out the camera buttons and storage.
// Only the page count changes. The vendor button array remains untouched.
enum { CTRL_DOTS=0x310, CTRL_INDEX=0x41c, CTRL_SNAP=0x5e0, CTRL_OFFSET=0x4a0, CTRL_END_SLOT=0x550, CTRL_OUTLINE=0x428, CTRL_STORAGE=0xb30, CTRL_PAGES=0x8e64 };
static void *device_page,*owner,*labels[7];
static int device_page_action,device_page_width;
static unsigned last_flags;
static int last_op;
static uint64_t last_job;
static void device_page_wifi(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=2;}
static void device_page_ssh(void *self,void *sender){(void)sender;if(self==device_page)device_page_action=3;}
static int progress_y,device_height;
static void *check_mark;
static void *action_group;
static void device_page_backup(void *self,void *sender){
    (void)sender;
    if(self&&self==action_group)device_page_action=4;
}
static const char *last_action;
static void draw_device_page(int w,int h){
    void *base=panel;panel=device_page;
    int mid=w/2,row=w<500?h/2-10:126;
    device_height=h;
    action_group=NULL;last_action=NULL;
    void (*slots[])(void *,void *)={device_page_wifi,device_page_ssh};
    for(int i=0;i<2;i++){
        int l=i?mid+7:0,r=i?w:mid-7;
        AcRect area={l,0,r,row};
        make_hit(area,slots[i]);rounded(area,surface);
        int x=w<500?(l+r)/2:l+42,y=w<500?row/4:row/2;
        if(i)terminal(x,y,white);
        else icon((AcRect){x-26,y-26,x+26,y+26},ew.wifi_icon);
        int left=w<500?l:l+86,top=w<500?row/2-25:16,align=w<500?0x12:0x11;
        void *title=make_text(panel,(AcRect){left,top,r,top+48},i?"SSH":"Wi-Fi",white);
        ew.text_alignment(title,align);
        labels[i+3]=caption((AcRect){left,top+47,r,top+94},"检查中",muted,align);
        if(w>=500)chevron(r-28,row/2,muted);
    }
    int top=row+16,y=w<500?top+18:top+32;
    box((AcRect){0,top,w,top+1},gray);
    labels[2]=make_text(panel,(AcRect){12,y,w-12,y+52},"NAS 备份",white);
    labels[5]=caption((AcRect){12,y+54,w-12,y+102},"检查中",muted,0x11);
    ew.text_alignment(labels[2],0x11);
    check_mark=ew.new_object(ew.group_class,NULL);
    ew.bounds(check_mark,(AcRect){w-88,y+20,w-16,y+92});
    ew.add(device_page,check_mark,0);
    panel=check_mark;
    for(int i=0;i<8;i++)box((AcRect){10+2*i,34+2*i,17+2*i,41+2*i},active);
    for(int i=0;i<18;i++)box((AcRect){25+2*i,48-2*i,32+2*i,55-2*i},active);
    ew.set_visible(check_mark,0);panel=device_page;
    progress_y=w<500?y+113:h-9;
    labels[6]=box((AcRect){12,progress_y,12,progress_y+4},gold);
    panel=base;
}
// A status is plain text. Only a visible button can submit a backup action.
static void card_action(const char *action){
    if(action==last_action)return;
    if(action_group)ew.remove(device_page,action_group);
    action_group=NULL;last_action=action;
    if(!action)return;
    int w=device_page_width,h=device_height;
    AcRect r=w<500?(AcRect){4,h-106,w-4,h-10}:(AcRect){w-224,186,w-4,276};
    void *base=panel;
    panel=action_group=ew.new_object(ew.group_class,NULL);
    ew.bounds(panel,r);
    AcRect local={0,0,r.x2-r.x1,r.y2-r.y1};
    make_hit(local,device_page_backup);box(local,0xff000000);rounded(local,gold);
    make_text(panel,local,action,0xff111111);
    ew.add(device_page,panel,0);
    panel=base;
}
static void update_cards(WifiRow *row,unsigned phase){
    unsigned f=row->flags;
    int p=row->db;
    ew.text_color(labels[3],f&WLAN_ON?active:muted);
    ew.text_color(labels[4],f&SSH_ON?active:muted);
    ew.text_string(labels[3],string(f&WLAN_ON?"已连接":f&AP_ON?"相机热点":"未连接"));
    ew.text_string(labels[4],string(f&SSH_ON?"已开启":"已关闭"));
    char line[112],detail[160];
    const char *title="NAS 备份",*action=NULL;
    const char *status=backup_status(line,sizeof line,phase,row->freq,f&HAS_NAS);
    int pct=0,done=0;
    if(running(phase)){
        if(phase==COUNTDOWN||phase==POWERDOWN)action="取消";
        if(transferring(phase)){
            title=phase==UPLOAD?"正在备份":"正在检查";
            action="暂停";
            pct=(shown_job>>8)&255;
            snprintf(detail,sizeof detail,"%u / %u    %s",(unsigned)(shown_job>>16)&0xfffff,
                (unsigned)(shown_job>>36)&0xfffff,phase==UPLOAD&&!(p&NEED_TRUST)&&strstr(row->name," MB/s")?row->name:"");
            status=detail;
        }
    }else if(!shown_op&&phase!=OFFLINE&&phase!=PAIRING){
        if(!can_start(f,p)){
            action=!(f&WLAN_ON)?"连接 Wi-Fi":p&NEED_TRUST?"去设置":"设置备份";
            status=!(f&WLAN_ON)?"未连接网络":p&NEED_TRUST?"请设置备份网络":"未设置保存位置";
        }else if(paused_phase(phase))action="继续备份";
        else if(row->freq==0&&(phase==IDLE||phase==EMPTY||phase==PREVIOUS||phase==VERIFIED||phase==CONFIGURED||phase==CHECKED)){
            done=1;status="没有新文件";
        }else if(row->freq>0||phase!=IDLE){
            action="立即备份";
            if(row->freq>0&&(phase==EMPTY||phase==CONFIGURED||phase==CHECKED||phase==VERIFIED)){
                snprintf(line,sizeof line,"待备份 %d 个",row->freq);status=line;
            }
        }
    }
    ew.set_visible(check_mark,done);
    card_action(action);
    int w=device_page_width,end=action&&w>=500?w-240:w-12;
    AcRect r=bounds_of(labels[5]);r.x2=end;ew.bounds(labels[5],r);
    ew.text_string(labels[2],string(title));
    ew.text_color(labels[5],done?active:muted);
    ew.text_string(labels[5],string(status));
    ew.bounds(labels[6],(AcRect){12,progress_y,12+(w-24)*pct/100,progress_y+4});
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
        ew.unlock(device_page);ew.unlock(owner);device_page=owner=action_group=NULL;last_action=NULL;device_page_action=0;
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
            last_flags=~0u;card_action(NULL);ew.set_visible(check_mark,0);
            for(int i=3;i<=5;i++)ew.text_string(labels[i],string("检查中"));
            if(changed)*changed=1;
        }
        return;
    }
    unsigned f=next.rows[0].flags,phase=ac_status.job&255;
    const char *prior=last_action;
    if(f!=last_flags||last_job!=ac_status.job||last_op!=ac_status.operation||memcmp(&next.rows[0],&networks.rows[0],sizeof(WifiRow))){
        last_flags=f;shown_job=last_job=ac_status.job;shown_op=last_op=ac_status.operation;
        update_cards(&next.rows[0],phase);
        if(changed)*changed=1;
    }
    networks=next;
    if(int_at(control,CTRL_INDEX)!=1)device_page_action=0;
    if(device_page_action){
        int action=device_page_action;device_page_action=0;
        if(action==4&&(!last_action||prior!=last_action))return;
        if(running(phase)){if(action==4)hub_input(1);return;}
        if(action==4&&can_start(f,next.rows[0].db)){hub_input(4);return;}

        pending_parent=control;show_panel();pending_parent=NULL;
        if(panel){networks=next;hub_input(action);wifi_dirty=1;paint_wifi();ac_status.entries++;}
        if(changed)*changed=1;
    }
}
