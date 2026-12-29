// Header shortcuts live outside the vendor list. Never renumber vendor rows.
static void *shortcut,*shortcut_owner;
static int shortcut_action;
static int shortcut_width;
static void shortcut_slot(void *self,void *sender){
    (void)sender;
    if(self==shortcut&&!panel)shortcut_action=1;
}
static void shortcut_tick(void *control,int32_t *changed){
    void *owner=settings?settings:control;
    if(panel)owner=NULL;
    if(shortcut&&(shortcut_owner!=owner||bounds_of(owner).x2-bounds_of(owner).x1!=shortcut_width)){
        if(pointer_at(shortcut,VIEW_PARENT)==shortcut_owner)ew.remove(shortcut_owner,shortcut);
        ew.unlock(shortcut);shortcut=shortcut_owner=NULL;shortcut_action=0;
        if(changed)*changed=1;
    }
    if(!owner)return;
    if(shortcut_action){
        shortcut_action=0;
        if(settings){open_pending=3;ac_status.entries++;}
        else if(control){pending_parent=control;open_pending=3;ac_status.entries++;}
        return;
    }
    if(shortcut)return;
    AcRect r=bounds_of(owner);
    int w=r.x2-r.x1,h=r.y2-r.y1;
    if(!((w==712&&h==400)||(w==400&&h==712)))return;
    shortcut_width=w;
    int x=settings?(w==400?60:78):10,y=settings?6:0;
    int width=w==400?78:156,height=settings?54:45;
    shortcut=ew.new_object(ew.group_class,NULL);ew.lock(shortcut);shortcut_owner=owner;
    ew.bounds(shortcut,(AcRect){x,y,x+width,y+height});
    void *base=panel;panel=shortcut;
    AcRect local={0,0,width,height};
    make_hit(local,shortcut_slot);box(local,0xff292929);
    make_text(shortcut,local,w==400?"NAS":"Wi-Fi / NAS",gold);
    panel=base;ew.add(owner,shortcut,0);
    if(changed)*changed=1;
}
