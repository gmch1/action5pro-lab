// SMB connection details are edited here only when needed.
static const char *names[]={"IP","Share","目录","User","密码"};

static void show_tools(void){
    button(0,(AcRect){10,6,115,60},"返回",gray);
    button(7,(AcRect){128,6,267,60},"扫码设置",gray);
    make_text(panel,(AcRect){280,4,531,64},!form_ready?"正在连接":!strcmp(networks.state,"invalid")?"请检查输入":"SMB",white);
    button(1,(AcRect){560,6,698,60},"保存",gold);
    for(int i=0;i<5;i++){
        int y=70+64*i;
        make_text(panel,(AcRect){12,y,178,y+56},names[i],white);
        button(2+i,(AcRect){180,y,696,y+56},i==4?(fields[i][0]?"已输入":"输入密码"):fields[i][0]?fields[i]:"点击输入",gray);
    }
}
static void tool_input(int n){
    if(n==0||n==7){enter_hub();if(n==7)ac_status.operation=4;return;}
    if(!form_ready||working())return;
    if(n==1){
        if(tools_request("setup","",fields))clear_password();
    }else if(n>=2&&n<=6){
        editor=n-2;clear_password();strcpy(password,fields[editor]);shifted=symbols=0;screen=KEYS;
    }
}
