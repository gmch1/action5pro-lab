// Exercise the real draw functions and callback owners without camera I/O.
#include "ui.c"
#include <assert.h>
AcStatus ac_status;
int copy_code(PairCode *out){(void)out;return 0;}
typedef struct view {
    char padding[VIEW_BOUNDS];
    AcRect rect;
    void *type,*font;
    char text[160];
    AcSlot press;
    struct view *parent;
    uint32_t color,align;
    int hidden;
} View;
static View pool[1200];
static int used;
static uint32_t now_ms;
static uint32_t ticks(void){return now_ms;}
static void *create(void *type,void *data){
    (void)data;assert(used<1200);
    View *v=&pool[used++];v->type=type;return v;
}
static void *identity(void *v,void *unused){(void)unused;return v;}
static void *literal(const char *s,int32_t len){(void)len;return (void*)s;}
static void assign(void *v,void *s){snprintf(((View*)v)->text,160,"%s",(char*)s);}
static void font(void *v,void *f){((View*)v)->font=f;}
static void color(void *v,uint32_t x){((View*)v)->color=x;}
static void align_text(void *v,uint32_t x){((View*)v)->align=x;}
static void hide(void *v,int32_t n){((View*)v)->hidden=!n;}
static void ignore(void *v,void *p){(void)v;(void)p;}
static void ignore_int(void *v,int32_t p){(void)v;(void)p;}
static void ignore_slot(void *v,AcSlot p){(void)v;(void)p;}
static void press(void *v,AcSlot p){((View*)v)->press=p;}
static void bounds(void *v,AcRect r){((View*)v)->rect=r;}
static void add(void *p,void *v,int32_t i){(void)i;((View*)v)->parent=p;}
static void detach(void *p,void *v){(void)p;((View*)v)->hidden=1;}
static void init(void){
    ew.group_class=&ew.group_class;ew.text_class=&ew.text_class;
    ew.rectangle_class=&ew.rectangle_class;ew.image_class=&ew.image_class;
    ew.small_font=&ew.small_font;ew.large_font=&ew.large_font;
    ew.wifi_icon=&ew.wifi_icon;ew.back_icon=&ew.back_icon;
    ew.new_object=create;ew.new_string=literal;ew.load_resource=identity;
    ew.text_string=assign;ew.text_color=ew.rectangle_color=color;
    ew.text_alignment=align_text;ew.image_bitmap=ew.text_font=font;
    ew.add=add;ew.remove=detach;ew.bounds=bounds;ew.set_visible=hide;
    ew.item_press=press;ew.item_disabled_press=ignore_slot;
    ew.item_count=ew.item_number=ew.item_disable=ignore_int;
    ew.item_options=ew.item_state=color;
    ew.item_icon=ew.item_heading=ew.item_foot=ew.item_string=ew.item_font=ew.item_prior_font=ignore;
    ew.ticks=ticks;
}
static int tap(int x,int y){
    for(int i=used-1;i>=0;i--){
        View *v=pool+i;
        if(!v->press.method)continue;
        int a=x,b=y,hidden=v->hidden;
        for(View *p=v->parent;p;p=p->parent){
            hidden|=p->hidden;a-=p->rect.x1;b-=p->rect.y1;
        }
        AcRect r=v->rect;
        if(!hidden&&a>=r.x1&&a<r.x2&&b>=r.y1&&b<r.y2){
            v->press.method(v->press.object,v);return 1;
        }
    }
    return 0;
}
int main(void){
    init();
    device_page=create(ew.group_class,NULL);device_page_width=640;
    draw_device_page(640,308);
    WifiRow row={.flags=WLAN_ON|HAS_NAS};
    update_cards(&row,EMPTY);
    assert(!tap(500,220)&&!tap(70,220));
    row.freq=12;
    update_cards(&row,IDLE);
    assert(!tap(70,220)&&tap(500,220)&&device_page_action==4);
    device_page_action=0;row.freq=0;
    update_cards(&row,EMPTY);
    assert(!tap(500,220)&&!device_page_action);
    row.flags=WLAN_ON;
    update_cards(&row,UNCONFIGURED);
    assert(tap(500,220)&&device_page_action==4);
    assert(tap(518,59)&&device_page_action==3);
    assert(tap(55,59)&&device_page_action==2);
    wifi_visible=1;screen=LIST;strcpy(networks.mode,"sta");
    wifi_input(9);assert(prompt==9);
    now_ms=200;wifi_input(9);assert(prompt==9);
    // A different action can still be queued: neither tap disconnected Wi-Fi.
    assert(wifi_request("scan","",""));
    wifi_reset();panel=wifi_group=create(ew.group_class,NULL);screen=SSH_VIEW;wifi_visible=3;
    strcpy(networks.mode,"ssh");strcpy(networks.ip,"192.0.2.1");networks.count=1;
    strcpy(networks.state,"off");networks.rows[0].freq=2222;
    int first=used;show_ssh();
    for(int i=first;i<used;i++)assert(!strstr(pool[i].text,"root@"));
    assert(tap(320,324)&&choice==9);
    strcpy(networks.state,"on");first=used;show_ssh();
    int commands=0;
    for(int i=first;i<used;i++)if(strstr(pool[i].text,"root@"))commands++;
    assert(commands==1);
    puts("rear controls OK");
    return 0;
}
