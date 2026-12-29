/* Adapted from AlliotTech/action-control (MIT). See LICENSE.AlliotTech. */
#define _GNU_SOURCE
#include <stdlib.h>
#include "gui.h"
#include "wifi.h"
#include <dlfcn.h>
#include <stddef.h>
#include <stdio.h>
#include <string.h>

/* Private EW fields below are valid ONLY for plugin.c's exact rear-GUI hash. */
enum {
    VIEW_PARENT=0x30, VIEW_BOUNDS=0x50,
    SETTINGS_LIST=0x13f8, SETTINGS_ITEM=0x1568, SETTINGS_LOAD_SLOT=0x1770,
    SETTINGS_INDEX=0x1ab4, SETTINGS_NATIVE_COUNT=0x2860,
    LIST_COUNT=0x6b8, ITEM_REFRESH_SLOT=0x1a0
};

static struct {
    void *sys_object,*sys_class;
    void *(*get_auto)(void *,void *);
    int32_t (*shutdown)(void *);
    void *group_class,*rectangle_class,*text_class,*item_class,*touch_class;
    void *playback_class,*settings_class,*control_class,*font_class,*font_resource,*font_zh_resource,*wrapper_class,*app_class,*liveview_class;
    void *(*new_object)(void *,void *);
    void *(*cast)(void *,void *);
    void *(*new_string)(const char *,int32_t);
    void *(*load_resource)(void *,void *);
    void (*lock)(void *);
    void (*unlock)(void *);
    uint32_t (*ticks)(void);
    void (*bounds)(void *,AcRect);
    void (*add)(void *,void *,int32_t);
    void (*remove)(void *,void *);
    void *(*next_view)(void *,void *,uint32_t);
    void (*embedded)(void *,int32_t);
    void (*text_string)(void *,void *);
    void (*text_font)(void *,void *);
    void (*text_color)(void *,uint32_t);
    void (*text_alignment)(void *,uint32_t);
    void (*rectangle_color)(void *,uint32_t);
    void (*item_string)(void *,void *);
    void (*item_heading)(void *,void *);
    void (*item_foot)(void *,void *);
    void (*item_icon)(void *,void *);
    void (*item_font)(void *,void *);
    void (*item_prior_font)(void *,void *);
    void (*item_options)(void *,uint32_t);
    void (*item_state)(void *,uint32_t);
    void (*item_disable)(void *,int32_t);
    void (*item_count)(void *,int32_t);
    void (*item_number)(void *,int32_t);
    void (*item_press)(void *,AcSlot);
    void (*item_disabled_press)(void *,AcSlot);
    void (*list_count)(void *,int32_t);
    void (*list_refresh)(void *,void *);
    void (*list_scroll)(void *,int32_t);
    void *(*list_item)(void *,int32_t);
    void (*native_load)(void *,void *);
    void (*open_settings)(void *,void *);
    int32_t (*touch_hit)(void *,int32_t,int32_t,AcPoint);
    int32_t (*touch_move)(void *,int32_t,AcPoint);
    void (*touch_point[4])(void *,AcPoint);
} ew;

static void *settings,*panel,*root_object,*pair_view,*live_page;
static int portrait;
static void *pending_parent,*shade;
static int auto_panel, dismiss_auto, has_shutdown;
static uint32_t close_at;
static void *values[3],*captions[3],*check_label,*note,*title_view,*settings_label,*tools_label,*history_label;
static Metrics metrics={.pending=-1,.free=-1};
static int in_history,history_index,history_changed;
static void *action_label,*action_bg,*bar;
static int previous[4],previous_op,previous_confirm;
static uint64_t previous_job;
static uint32_t confirmed_at;
enum {NO_CONFIRM,CONFIRM_UPLOAD,CONFIRM_CANCEL,CONFIRM_DISCARD};
static int confirm,confirm_demo;
static int paused_phase(unsigned phase){return phase==PAUSED || phase==CLEANUP_FAILED;}
static int transferring(unsigned phase){return phase>=SCAN && phase<=RECHECK;}
static int confirmed(int kind){
    uint32_t now=ew.ticks();
    if(confirm==kind && now-confirmed_at<8000){
        if(now-confirmed_at<400)return 0;
        confirm=NO_CONFIRM;
        return 1;
    }
    confirmed_at=now;
    confirm=kind;
    return 0;
}
static AcSlot original_load;
static int open_pending,close_pending;
static void wifi_reset(void);
static void hub_reset(void);
static void back_to_hub(void);
static uint32_t last_scan;
#ifdef LAB_INPUT
static struct {int active;uint32_t start,duration;AcPoint from,to;} gesture;
#endif

static void *pointer_at(void *object,size_t offset) {
    void *value;memcpy(&value,(char *)object+offset,sizeof(value));return value;
}
static int32_t int_at(void *object,size_t offset) {
    int32_t value;memcpy(&value,(char *)object+offset,sizeof(value));return value;
}
static AcRect bounds_of(void *object) {
    AcRect value;memcpy(&value,(char *)object+VIEW_BOUNDS,sizeof(value));return value;
}
static void *string(const char *text) {return ew.new_string(text,(int32_t)strlen(text));}
int ac_ui_prepare(void) {
#define RESOLVE(field,name) do {void *symbol=dlsym(RTLD_DEFAULT,name); if(!symbol)return -1; memcpy(&ew.field,&symbol,sizeof(symbol));} while(0)
    RESOLVE(sys_object,"ArchwaygSystem");
    RESOLVE(sys_class,"__vmt_ArchwaySystem");
    RESOLVE(get_auto,"EwGetAutoObject");
    RESOLVE(shutdown,"ArchwaySystem_OnGetInShutdownProgress");
    RESOLVE(group_class,"__vmt_CoreGroup");
    RESOLVE(rectangle_class,"__vmt_ViewsRectangle");
    RESOLVE(text_class,"__vmt_ViewsText");
    RESOLVE(item_class,"__vmt_WidgetsListItem");
    RESOLVE(touch_class,"__vmt_CoreSimpleTouchHandler");
    RESOLVE(settings_class,"__vmt_CameraCtrlCameraSettingPage");
    RESOLVE(playback_class,"__vmt_PlaybackPlaybackControlPage");
    RESOLVE(control_class,"__vmt_CameraCtrlCameraCtrlPage");
    RESOLVE(wrapper_class,"__vmt_TestTestApp");
    RESOLVE(app_class,"__vmt_OsmoGuiOsmoApp");
    RESOLVE(liveview_class,"__vmt_OsmoGuiLiveviewLayer");
    RESOLVE(font_class,"__vmt_ResourcesFont");
    RESOLVE(font_resource,"FontsSize32Default");
    RESOLVE(font_zh_resource,"FontsSize32ZH");
    RESOLVE(new_object,"EwNewObjectIndirect");
    RESOLVE(cast,"EwCastObject");
    RESOLVE(new_string,"EwNewStringUtf8");
    RESOLVE(load_resource,"EwLoadResource");
    RESOLVE(lock,"EwLockObject");
    RESOLVE(unlock,"EwUnlockObject");
    RESOLVE(ticks,"EwGetTicks");
    RESOLVE(bounds,"CoreRectView__OnSetBounds");
    RESOLVE(add,"CoreGroup__Add");
    RESOLVE(remove,"CoreGroup__Remove");
    RESOLVE(next_view,"CoreGroup_FindNextView");
    RESOLVE(embedded,"CoreGroup_OnSetEmbedded");
    RESOLVE(text_string,"ViewsText_OnSetString");
    RESOLVE(text_font,"ViewsText_OnSetFont");
    RESOLVE(text_color,"ViewsText_OnSetColor");
    RESOLVE(text_alignment,"ViewsText_OnSetAlignment");
    RESOLVE(rectangle_color,"ViewsRectangle_OnSetColor");
    RESOLVE(item_string,"WidgetsListItem_OnSetMainString");
    RESOLVE(item_heading,"WidgetsListItem_OnSetHeadingString");
    RESOLVE(item_foot,"WidgetsListItem_OnSetFootFontString");
    RESOLVE(item_icon,"WidgetsListItem_OnSetIconBitmap");
    RESOLVE(item_font,"WidgetsListItem_OnSetAddtionalFont");
    RESOLVE(item_prior_font,"WidgetsListItem_OnSetPriorFont");
    RESOLVE(item_options,"WidgetsListItem_OnSetP2_Option");
    RESOLVE(item_state,"WidgetsListItem_OnSetP3_State");
    RESOLVE(item_disable,"WidgetsListItem_OnSetDisable");
    RESOLVE(item_count,"WidgetsListItem_OnSetItemCount");
    RESOLVE(item_number,"WidgetsListItem_OnSetItemNumber");
    RESOLVE(item_press,"WidgetsListItem_OnSetOnPressSlot");
    RESOLVE(item_disabled_press,"WidgetsListItem_OnSetOnPressDisableSlot");
    RESOLVE(list_count,"WidgetsVerticalList_OnSetNoOfItems");
    RESOLVE(list_refresh,"WidgetsVerticalList_RefreshLayout");
    RESOLVE(list_scroll,"WidgetsVerticalList_OnSetScrollOffset");
    RESOLVE(list_item,"WidgetsVerticalList_GetViewForItem");
    RESOLVE(native_load,"CameraCtrlCameraSettingPage_OnLoadItem");
    RESOLVE(open_settings,"CameraCtrlCameraCtrlPage_OnPressSetting");
    RESOLVE(touch_hit,"CoreRoot__DriveMultiTouchHitting");
    RESOLVE(touch_move,"CoreRoot__DriveMultiTouchMovement");
    RESOLVE(touch_point[0],"CoreQuadView__OnSetPoint1");
    RESOLVE(touch_point[1],"CoreQuadView__OnSetPoint2");
    RESOLVE(touch_point[2],"CoreQuadView__OnSetPoint3");
    RESOLVE(touch_point[3],"CoreQuadView__OnSetPoint4");
#undef RESOLVE
    return 0;
}

#ifdef LAB_INPUT
static void *find_group(void *group,void *type,int depth,int *budget) {
    if(depth>24 || --*budget<0)return NULL;
    if(ew.cast(group,type))return group;
    void *child=NULL;
    while((child=ew.next_view(group,child,0)) && *budget>0) {
        if(child==panel)continue;
        if(ew.cast(child,ew.group_class)) {
            void *found=find_group(child,type,depth+1,budget);
            if(found)return found;
        } else --*budget;
    }
    return NULL;
}
static void *find(void *type) {int budget=4096;return find_group(root_object,type,0,&budget);}

/* Single DFS that records the first match of each of three vtables. The scan
   loop needs settings/control/liveview every 50ms; one traversal covers the
   same nodes as three separate find() calls at a third of the cast cost. */
#endif
static void *playback_page;
static void find_three(void *group,void *ta,void *tb,void *tc,void **oa,void **ob,void **oc,int depth,int *budget) {
    if(depth>24 || --*budget<0)return;
    if(!playback_page&&ew.cast(group,ew.playback_class))playback_page=group;
    if(!*oa && ew.cast(group,ta))*oa=group;
    if(!*ob && ew.cast(group,tb))*ob=group;
    if(!*oc && ew.cast(group,tc))*oc=group;
    if(*oa && *ob && *oc)return;
    void *child=NULL;
    while((child=ew.next_view(group,child,0)) && *budget>0) {
        if(child==panel)continue;
        if(ew.cast(child,ew.group_class)) {
            find_three(child,ta,tb,tc,oa,ob,oc,depth+1,budget);
            if(*oa && *ob && *oc)return;
        } else --*budget;
    }
}

static void open_slot(void *self,void *sender) {
    (void)sender;
    if(self==settings) {open_pending=1;atomic_fetch_add(&ac_status.entries,1);}
}
static void wifi_slot(void *self,void *sender){
    (void)sender;
    if(self==settings){open_pending=2;ac_status.entries++;}
}
static int running(unsigned phase){return (phase>=CONNECTING && phase<=STOPPING)||phase==COUNTDOWN||phase==RESTORING||phase==VALIDATING||phase==POWERDOWN;}
static void close_slot(void *self,void *sender){
    (void)sender;
    if(self!=panel)return;
    if(in_history){in_history=0;history_changed=1;}
    if(auto_panel)dismiss_auto=1;
    close_pending=(auto_panel||running(ac_status.job&255)||paused_phase(ac_status.job&255))?1:2;
    ac_status.closes++;
}

static void action_slot(void *self,void *sender){
    (void)sender;
    unsigned phase=ac_status.job&255;
    if(self!=panel || ac_status.operation || phase==OFFLINE || phase==STOPPING || phase==RESTORING || phase==PAIRING)return;
    if(in_history){if(history_index+1<metrics.count)history_index++;history_changed=1;return;}
    if(phase==UNCONFIGURED){ac_status.operation=4;return;}
    if(running(phase)){
        if(!transferring(phase)||confirmed(CONFIRM_CANCEL))ac_status.operation=2;
        return;
    }
    int demo=(int)(ac_status.job>>56);
    if(demo!=confirm_demo)confirm=NO_CONFIRM;
    confirm_demo=demo;
    if(confirmed(CONFIRM_UPLOAD)){
        ac_status.nas=0;
        ac_status.operation=demo?3:1;
    }
}

static void check_slot(void *self,void *sender){
    (void)sender;
    if(self!=panel || ac_status.operation)return;
    unsigned phase=ac_status.job&255;
    if(phase>=SCAN&&phase<=RECHECK){close_slot(self,sender);return;}
    if(running(phase))return;
    if(in_history){if(history_index>0)history_index--;history_changed=1;return;}
    if(paused_phase(phase)){
        if(confirmed(CONFIRM_DISCARD))ac_status.operation=8;
        return;
    }
    confirm=0; ac_status.operation=6;ac_status.clicks++;
}
static void pair_slot(void *self,void *sender){
    (void)sender;
    if(self!=panel || ac_status.operation || running(ac_status.job&255))return;
    if(in_history)return;
    confirm=0;
    ac_status.operation=(ac_status.job&255)==PAIRING?5:4;
}

static void configure_item(void *item,const char *title,void *self,void (*method)(void *,void *)) {
    /* LayoutConfig: bit 1 enables the main label; bit 4 enables the arrow.
       Bit 0 enables an icon, so 0x11 produced a clickable but unlabeled row. */
    ew.item_options(item,0x12);
    ew.item_state(item,0);
    ew.item_disable(item,0);
    ew.item_icon(item,NULL);
    ew.item_font(item,NULL);
    ew.item_prior_font(item,NULL); /* Use the native language-aware label font. */
    ew.item_heading(item,string(""));
    ew.item_foot(item,string(""));
    ew.item_string(item,string(title));
    ew.item_press(item,(AcSlot){self,method});
    ew.item_disabled_press(item,(AcSlot){0});
}

static void menu_load(void *self,void *sender) {
    if(self!=settings)return;
    int count=int_at(self,SETTINGS_NATIVE_COUNT),index=int_at(self,SETTINGS_INDEX);
    if(index!=count && index!=count+1) {
        if(original_load.method)original_load.method(original_load.object,sender);
        return;
    }
    void *item=ew.cast(pointer_at(self,SETTINGS_ITEM),ew.item_class);
    if(!item)return;
    if(index==count)configure_item(item,"Wi-Fi 网络管理",self,wifi_slot);
    else configure_item(item,"NAS 无线备份",self,open_slot);
    ew.item_count(item,1);
    ew.item_number(item,0);
    ew.embedded(item,1);
    AcSlot refresh={(char *)self+SETTINGS_LIST,ew.list_refresh};
    memcpy((char *)item+ITEM_REFRESH_SLOT,&refresh,sizeof(refresh));
    AcRect r=bounds_of(item),page=bounds_of(self);
    r.x2=r.x1+page.x2-page.x1-32;
    ew.bounds(item,r);
    atomic_fetch_add(&ac_status.menu_loads,1);
}

static void hide_panel(void) {
    if(!panel)return;
    void *parent=pointer_at(panel,VIEW_PARENT);
    if(parent)ew.remove(parent,panel);
    ew.unlock(panel);
    if(pair_view && (ac_status.job&255)==PAIRING)ac_status.operation=5;
    pair_view=NULL;auto_panel=0;shade=NULL;portrait=0;
    wifi_reset();hub_reset();
    panel=NULL; in_history=0; note=check_label=NULL; memset(values,0,sizeof(values));
    atomic_store(&ac_status.panel_visible,0);
}

static void *make_text(void *parent,AcRect rect,const char *text,uint32_t color) {
    void *view=ew.new_object(ew.text_class,NULL);
    ew.bounds(view,rect);
    ew.text_string(view,string(text));
    void *font=ew.font_resource;
    for(const unsigned char *p=(const unsigned char *)text;*p;++p)
        if(*p>=0x80){font=ew.font_zh_resource;break;}
    ew.text_font(view,ew.load_resource(font,ew.font_class));
    ew.text_color(view,color);
    ew.text_alignment(view,0x12); /* Horizontally and vertically centered. */
    ew.add(parent,view,0);
    return view;
}

/* Invisible clickable overlay: an item with no label/icon/arrow, sized to the
   graphic beneath it, so a press slot fires without the native row chrome. */
static void make_hit(AcRect rect,void (*slot)(void *,void *)) {
    void *item=ew.new_object(ew.item_class,NULL);
    configure_item(item,"",panel,slot);
    ew.item_options(item,0);
    ew.item_count(item,1);ew.item_number(item,0);
    ew.bounds(item,rect);
    ew.add(panel,item,0);
}

static void *box(AcRect rect,uint32_t color) {
    void *view=ew.new_object(ew.rectangle_class,NULL);
    ew.bounds(view,rect);
    ew.rectangle_color(view,color);
    ew.add(panel,view,0);
    return view;
}

#include "wifi_view.inc"

static void pairing(void){
    PairCode q;
    if(pair_view || !copy_code(&q))return;
    pair_view=ew.new_object(ew.group_class,NULL);
    int w=portrait?400:712,h=portrait?712:400;
    ew.bounds(pair_view,(AcRect){0,0,w,h});
    void *base=panel;
    panel=pair_view;
    box((AcRect){0,0,w,h},0xff161616);
    void *shield=ew.new_object(ew.touch_class,NULL);
    AcPoint corners[]={{0,0},{w,0},{w,h},{0,h}};
    for(int i=0;i<4;i++)ew.touch_point[i](shield,corners[i]);
    ew.add(panel,shield,0);
    int scale=336/q.size,origin=(portrait?200:190)-scale*q.size/2;
    box(portrait?(AcRect){28,16,372,360}:(AcRect){18,28,362,372},0xffffffff);
    for(int y=0;y<q.size;y++){
        for(int x=0;x<q.size;){
            if(!q.matrix[y*q.size+x]){x++;continue;}
            int first=x++;
            while(x<q.size && q.matrix[y*q.size+x])x++;
            box((AcRect){origin+first*scale,origin+(portrait?-12:10)+y*scale,origin+x*scale,origin+(portrait?-12:10)+(y+1)*scale},0xff000000);
        }
    }
    make_text(panel,portrait?(AcRect){4,364,396,410}:(AcRect){366,9,706,55},"手机扫码  3 分钟内有效",0xffffffff);
    make_text(panel,portrait?(AcRect){4,412,396,456}:(AcRect){366,57,706,101},"PC   HTTPS",0xffcecece);
    make_text(panel,portrait?(AcRect){4,454,396,499}:(AcRect){364,99,710,144},q.endpoint,0xffffffff);
    char pin[48];
    snprintf(pin,sizeof pin,"PIN   %.4s  %.4s",q.pin,q.pin+4);
    make_text(panel,portrait?(AcRect){4,501,396,552}:(AcRect){366,146,706,197},pin,0xff36ceff);
    make_text(panel,portrait?(AcRect){4,555,396,599}:(AcRect){366,200,706,244},"SHA256 前 12 位",0xffcecece);
    make_text(panel,portrait?(AcRect){4,597,396,644}:(AcRect){366,242,706,289},q.fingerprint,0xffffffff);
    panel=base;
    void *hit=ew.new_object(ew.item_class,NULL);
    configure_item(hit,"",panel,pair_slot);
    ew.item_options(hit,0);ew.item_count(hit,1);ew.item_number(hit,0);
    AcRect back=portrait?(AcRect){35,648,365,705}:(AcRect){394,304,680,374};
    ew.bounds(hit,back);ew.add(pair_view,hit,0);
    panel=pair_view;
    box(back,0xff393939);
    make_text(panel,back,"关闭",0xffffffff);
    panel=base;
    ew.add(panel,pair_view,0);
}

#include "dashboard.inc"
static void refresh(int32_t *changed) {
    if(!panel)return;
    if(wifi_visible){wifi_tick(changed);return;}
    int current[]={ac_status.wireless,ac_status.free_gib,ac_status.battery,ac_status.nas};
    uint64_t job=ac_status.job;
    int op=ac_status.operation,phase=job&255;
    if(phase==PAIRING && !pair_view){pairing();if(changed)*changed=1;}
    if(phase!=PAIRING && pair_view){ew.remove(panel,pair_view);pair_view=NULL;if(return_hub&&!running(phase)){return_hub=0;back_to_hub();if(changed)*changed=1;return;}return_hub=0;if(changed)*changed=1;}
    if(confirm && (confirm_demo!=(int)(job>>56) || ew.ticks()-confirmed_at>=8000 ||
       (confirm==CONFIRM_UPLOAD && running(phase)) ||
       (confirm==CONFIRM_CANCEL && !transferring(phase)) ||
       (confirm==CONFIRM_DISCARD && !paused_phase(phase)) || phase==OFFLINE))confirm=0;
    if(copy_metrics(&metrics))history_changed=1;
    if(from_hub&&!in_history&&!confirm&&!op&&!pair_view&&(phase==VERIFIED||phase==EMPTY)){
        back_page=BACKUP;back_to_hub();if(changed)*changed=1;return;
    }
    if(!history_changed&&!memcmp(current,previous,sizeof(current)) && job==previous_job && previous_op==op && previous_confirm==confirm)return;
    previous_job=job; previous_op=op; previous_confirm=confirm;
    memcpy(previous,current,sizeof(current));
    history_changed=0;
    confirm_demo=(int)(job>>56);
    render_dashboard(phase,op,(job>>16)&0xfffff,(job>>36)&0xfffff,(job>>8)&255);
    if(changed)*changed=1;
}

static void show_panel(void) {
    if(panel)return;
    void *parent=pending_parent?pending_parent:settings?settings:live_page;
    if(!parent){atomic_store(&ac_status.error,12);return;}
    AcRect r=bounds_of(parent);
    int width=r.x2-r.x1,height=r.y2-r.y1;
    if(!((width==712&&height==400)||(width==400&&height==712)))return;
    portrait=width==400;shade=pending_parent;
    auto_panel=!settings&&!shade;close_at=0;
    panel=ew.new_object(ew.group_class,NULL);
    ew.lock(panel);
    ew.bounds(panel,(AcRect){0,0,width,height});
    void *background=ew.new_object(ew.rectangle_class,NULL);
    ew.bounds(background,(AcRect){0,0,width,height});
    ew.rectangle_color(background,0xff161616);
    ew.add(panel,background,0);
    /* Consume uncovered touches so they cannot activate a native row behind us. */
    void *blocker=ew.new_object(ew.touch_class,NULL);
    AcPoint corners[]={{0,0},{width,0},{width,height},{0,height}};
    for(int i=0;i<4;i++)ew.touch_point[i](blocker,corners[i]);
    ew.add(panel,blocker,0);
    if(open_pending==2){
        wifi_reset();wifi_visible=1;
        wifi_request("scan","","");
        paint_wifi();
        ew.add(parent,panel,0);ac_status.panel_visible=1;return;
    }
    AcRect left,test,action;
    if(portrait){
        make_hit((AcRect){0,0,106,66},close_slot);
        make_text(panel,(AcRect){0,0,106,66},"返回",light);
        make_hit((AcRect){110,0,236,66},tools_slot);
        tools_label=make_text(panel,(AcRect){110,0,236,66},"管理",gold);
        make_hit((AcRect){240,0,400,66},pair_slot);
        settings_label=make_text(panel,(AcRect){240,0,400,66},"手机管理",gold);
        title_view=make_text(panel,(AcRect){0,68,400,126},"NAS 无线备份",light);
        for(int i=0;i<3;i++){
            int y=134+78*i;
            box((AcRect){14,y,386,y+70},0xff252525);
            captions[i]=make_text(panel,(AcRect){15,y,180,y+70},"素材",muted);
            values[i]=make_text(panel,(AcRect){180,y,385,y+70},"未知",light);
        }
        note=make_text(panel,(AcRect){6,370,394,459},"检查中",muted);
        box((AcRect){14,466,386,474},0xff393939);
        bar=box((AcRect){14,466,15,474},gold);
        left=(AcRect){14,505,193,581};test=(AcRect){206,505,386,581};action=(AcRect){14,599,386,684};
    }else{
    make_hit((AcRect){0,0,137,68},close_slot);
    make_text(panel,(AcRect){4,4,134,64},"返回",0xffdedede);
    make_hit((AcRect){570,0,712,68},pair_slot);
    settings_label=make_text(panel,(AcRect){575,4,707,64},"设置",gold);
    make_hit((AcRect){420,0,565,68},tools_slot);
    tools_label=make_text(panel,(AcRect){421,4,564,64},"管理",gold);
    title_view=make_text(panel,(AcRect){136,4,420,64},"NAS 无线备份",light);
    for(int i=0;i<3;i++){
        int x=24+i*224;
        box((AcRect){x,77,x+216,192},0xff252525);
        captions[i]=make_text(panel,(AcRect){x,83,x+216,130},"素材",muted);
        values[i]=make_text(panel,(AcRect){x,132,x+216,186},"未知",light);
    }
    note=make_text(panel,(AcRect){8,197,704,246},"检查中",muted);
    box((AcRect){24,255,688,263},0xff393939);
    bar=box((AcRect){24,255,25,263},gold);
    left=(AcRect){24,292,211,371};test=(AcRect){224,292,411,371};action=(AcRect){424,292,688,371};
    }
    make_hit(left,history_slot);make_hit(test,check_slot);make_hit(action,action_slot);
    box(left,gray);box(test,gray);action_bg=box(action,gold);
    history_label=make_text(panel,left,"备份记录",light);
    check_label=make_text(panel,test,"检测连接",light);
    action_label=make_text(panel,action,"立即备份",0xff101010);
    in_history=0;history_changed=1;
    confirm=0;

    memset(previous,0xff,sizeof(previous));
    if(ac_status.nas!=1)ac_status.nas=0;
    if(open_pending==3||open_pending==1){
        from_hub=open_pending==3?1:2;
        back_page=open_pending==3?HUB:BACKUP;
        if(!running(ac_status.job&255)&&!paused_phase(ac_status.job&255)){enter_hub();screen=back_page;paint_wifi();}
    }
    ew.add(parent,panel,0);
    atomic_store(&ac_status.panel_visible,1);
}

static void detach_menu(void) {
    if(!settings)return;
    hide_panel();
    AcSlot current;memcpy(&current,(char *)settings+SETTINGS_LOAD_SLOT,sizeof(current));
    if(current.object==settings && current.method==menu_load) {
        memcpy((char *)settings+SETTINGS_LOAD_SLOT,&original_load,sizeof(original_load));
        int count=int_at(settings,SETTINGS_NATIVE_COUNT);
        if(count==29 || count==32)ew.list_count((char *)settings+SETTINGS_LIST,count);
    }
    ew.unlock(settings);settings=NULL;original_load=(AcSlot){0};
    atomic_store(&ac_status.menu_attached,0);
}

static void inspect_menu(void *page,void *control) {
    atomic_store(&ac_status.control_found,control!=NULL);
    if(page!=settings)detach_menu();
    if(!page)return;
    AcRect viewport=bounds_of(page);
    int w=viewport.x2-viewport.x1,h=viewport.y2-viewport.y1;
    if(!((w==712&&h==400)||(w==400&&h==712))){
        detach_menu();
        return;
    }
    int count=int_at(page,SETTINGS_NATIVE_COUNT);
    /* Init briefly uses six rows before its queued onDebugMode signal runs. */
    if(count!=29 && count!=32)return;
    if(!settings) {
        AcSlot slot;memcpy(&slot,(char *)page+SETTINGS_LOAD_SLOT,sizeof(slot));
        if(slot.object!=page || slot.method!=ew.native_load) {atomic_store(&ac_status.error,6);return;}
        ew.lock(page);settings=page;original_load=slot;
        slot=(AcSlot){page,menu_load};
        memcpy((char *)page+SETTINGS_LOAD_SLOT,&slot,sizeof(slot));
    }
    void *list=(char *)page+SETTINGS_LIST;
    if(int_at(list,LIST_COUNT)!=count+2)ew.list_count(list,count+2);
    atomic_store(&ac_status.native_items,count);
    atomic_store(&ac_status.menu_attached,1);
}

#ifdef LAB_INPUT
static AcPoint physical_point(AcPoint scene) {
    /* Inverse of OsmoGuiOsmoApp's transform from the 400 x 712 touch surface. */
    switch(int_at(root_object,0x4cd0)) {
        case 0:return scene;
        case 1:return (AcPoint){scene.y,712-scene.x};
        case 2:return (AcPoint){400-scene.x,712-scene.y};
        case 3:return (AcPoint){400-scene.y,scene.x};
        default:return (AcPoint){-1,-1};
    }
}

static void start_gesture(int command) {
    uint64_t from=atomic_load(&ac_status.point_from),to=atomic_load(&ac_status.point_to);
    gesture.from=(AcPoint){(int32_t)from,(int32_t)(from>>32)};
    gesture.to=(AcPoint){(int32_t)to,(int32_t)(to>>32)};
    int width=atomic_load(&ac_status.root_width),height=atomic_load(&ac_status.root_height);
    if(gesture.from.x>=width || gesture.to.x>=width ||
       gesture.from.y>=height || gesture.to.y>=height) {atomic_store(&ac_status.command_result,-4);return;}
    gesture.duration=command==4?80:320;
    gesture.start=ew.ticks();gesture.active=1;
    int hit=ew.touch_hit(root_object,1,0,physical_point(gesture.from));
    if(hit)atomic_fetch_add(&ac_status.touch_hits,1);

}

#endif
// Noninteractive status in the system control shade. Never intercept a gesture.
static void update_badge(void *owner,int32_t *changed){
    static void *badge,*parent;
    static uint64_t last;
    uint64_t job=ac_status.job;
    unsigned phase=job&255;
    int album=owner&&owner==playback_page;
    int mark=album?ac_status.mark:0;
    if(panel||(album?!mark:(!running(phase)&&phase!=PAUSED)))owner=NULL;
    if(album)job=((uint64_t)mark<<58);
    if(owner!=parent&&badge){
        if(pointer_at(badge,VIEW_PARENT)==parent)ew.remove(parent,badge);
        ew.unlock(badge);badge=parent=NULL;
        if(changed)*changed=1;
    }
    if(!owner)return;
    AcRect r=bounds_of(owner);
    if(r.x2-r.x1!=712||r.y2-r.y1!=400)return;
    if(!badge){
        badge=make_text(owner,album?(AcRect){216,4,496,48}:(AcRect){196,350,516,398},"NAS 备份",gold);
        ew.lock(badge);parent=owner;last=0;
    }
    if(last==job)return;
    last=job;
    char text[80];
    if(album)snprintf(text,sizeof text,"%s",mark==1?"NAS 已核验":"NAS 待备份");
    else if(transferring(phase))snprintf(text,sizeof text,"NAS   %u / %u",(unsigned)(job>>16)&0xfffff,(unsigned)(job>>36)&0xfffff);
    else snprintf(text,sizeof text,"%s",phase==PAUSED?"NAS 已暂停":phase==POWERDOWN?"即将关机":"NAS 备份");
    put(badge,text,mark==1?success:gold);if(changed)*changed=1;
}

#include "shortcut.inc"
void ac_ui_tick(void *context,int32_t *changed) {
    void *outer=pointer_at(context,0);
    if(!outer)return;
    /* TestTestApp delegates rendering/input to its independent Application root. */
    void *application=ew.cast(outer,ew.wrapper_class)?pointer_at(outer,0x4b0):outer;
    void *root=application?ew.cast(application,ew.app_class):NULL;
    if(!root)return;
    if(root_object && root!=root_object) {detach_menu();hide_panel();}
    root_object=root;
    uint32_t now=ew.ticks();
    if(!last_scan || now-last_scan>=50) {
        void *page=NULL,*control=NULL,*liveview=NULL;int budget=4096;
        playback_page=NULL;
        find_three(root_object,ew.settings_class,ew.control_class,ew.liveview_class,&page,&control,&liveview,0,&budget);
        AcRect r=bounds_of(settings?settings:(liveview?liveview:root_object));
        atomic_store(&ac_status.root_width,r.x2-r.x1);
        atomic_store(&ac_status.root_height,r.y2-r.y1);
        if(panel){
            void *parent=pointer_at(panel,VIEW_PARENT);
            AcRect dims=parent?bounds_of(parent):(AcRect){0};
            if(!parent || (shade&&(shade!=control||page)) || dims.x2-dims.x1!=(portrait?400:712)||dims.y2-dims.y1!=(portrait?712:400)){
                hide_panel();if(changed)*changed=1;
            }
        }
        inspect_menu(page,control);
        shortcut_tick(control,changed);
        int playing=playback_page&&!page&&!control&&!panel;
        ac_status.playback=playing;
        update_badge(playing?playback_page:page?NULL:control,changed);
        void *sys=ew.get_auto(ew.sys_object,ew.sys_class);
        if(sys){
            int active=ew.shutdown(sys)!=0;
            if(active&&!has_shutdown)ac_status.shutdown=1;
            has_shutdown=active;
        }
        unsigned phase=ac_status.job&255;
        if(auto_panel && !running(phase) && phase!=PAIRING && !close_at)close_at=now;
        if(running(phase))close_at=0;
        if(auto_panel && (live_page!=liveview||control||page||phase==DEFERRED||
                         (close_at && now-close_at>10000 && phase!=PAIRING))){
            hide_panel();if(changed)*changed=1;
        }
        live_page=liveview;
        if(phase!=COUNTDOWN&&phase!=POWERDOWN)dismiss_auto=0;
        if(!dismiss_auto && !panel && !page && !control && liveview && (phase==COUNTDOWN||phase==POWERDOWN)){
            show_panel();if(changed)*changed=1;
        }
        last_scan=now;
    }
#ifdef LAB_INPUT
    if(gesture.active) {
        uint32_t elapsed=now-gesture.start;
        if(elapsed>gesture.duration)elapsed=gesture.duration;
        AcPoint at={gesture.from.x+(gesture.to.x-gesture.from.x)*(int)elapsed/(int)gesture.duration,
                    gesture.from.y+(gesture.to.y-gesture.from.y)*(int)elapsed/(int)gesture.duration};
        ew.touch_move(root_object,0,physical_point(at));
        if(elapsed==gesture.duration) {
            ew.touch_hit(root_object,0,0,physical_point(gesture.to));
            gesture.active=0;atomic_store(&ac_status.command_result,1);
        }
        if(changed)*changed=1;
    }
    int command=gesture.active?0:atomic_exchange(&ac_status.command,0);
    if(command) {
        atomic_store(&ac_status.command_result,0);
        if(command==3) {
            void *control=find(ew.control_class);
            if(control)ew.open_settings(control,control);
            else atomic_store(&ac_status.command_result,-3);
        } else if(command==4 || command==5)start_gesture(command);
        else if(command==6 && settings) {
            void *list=(char *)settings+SETTINGS_LIST;
            void *item=ew.list_item(list,int_at(settings,SETTINGS_NATIVE_COUNT)+1);
            if(item) {
                AcRect row=bounds_of(item),viewport=bounds_of(list);
                int32_t offset=int_at(list,0x6c0);
                ew.list_scroll(list,offset+(viewport.y2-viewport.y1)-16-row.y2);
            } else atomic_store(&ac_status.command_result,-6);
        }
        if(changed)*changed=1;
    }
#endif
    if(close_pending) {if(close_pending==2&&panel)back_to_hub();else hide_panel();close_pending=0;if(changed)*changed=1;}
    if(open_pending) {show_panel();pending_parent=NULL;open_pending=0;if(changed)*changed=1;}
    refresh(changed);
}
