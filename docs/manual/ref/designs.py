# Makes a small design per item type (with something inside the containers), for the pictures of the manual, and one
# design with every type, for the methods of gui/gui.cgr.
import json, base64
T = json.load(open('/tmp/ref/types.json'))
types, theme = T['types'], T['theme']
logo = 'data:image/png;base64,' + base64.b64encode(open('/tmp/manual/cgr-small.png', 'rb').read()).decode()

def item(typ, name, parent='', left=12, top=12, w=None, h=None, **props):
    kind = typ
    d = types[kind]
    p = dict(d['defaults'])
    if d.get('captionFromName'):
        p['caption'] = name
    p.update(theme.get(kind, {}))
    p.update(enabled=True, visible=True, hint='')
    p.update(props)
    ev = {d['autoEvent']: name + d['autoEvent'][2:]} if d.get('autoEvent') else {}
    return dict(type=kind, name=name, parent=parent, left=left, top=top,
                width=w if w is not None else d['width'], height=h if h is not None else d['height'], props=p, events=ev)

def design(widgets, w, h):
    return dict(version=1, gui=dict(caption='Example', width=w, height=h, color=''), widgets=widgets)

out = {}
for kind in types:
    n = kind + '1'
    extra = []
    size = None
    if kind == 'GroupBox':
        main = item(kind, n, w=260, h=110)
        extra = [item('Label', 'Label1', n, 14, 24, caption='Name'), item('Edit', 'Edit1', n, 80, 22, w=160, placeholder='Ada Lovelace')]
    elif kind == 'Panel':
        main = item(kind, n, w=260, h=80)
        extra = [item('Label', 'Label1', n, 14, 12, caption='A panel holds items'), item('Button', 'Button1', n, 14, 38, caption='OK')]
    elif kind == 'FlexBox':
        main = item(kind, n, w=320, h=56, direction='row', gap=8, padding=8, align='center', framed=True)
        extra = [item('Button', 'Button%d' % i, n, caption=c) for i, c in [(1, 'One'), (2, 'Two'), (3, 'Three')]]
    elif kind == 'GridBox':
        main = item(kind, n, w=300, h=90, columns=3, framed=True)
        extra = [item('Button', 'Button%d' % i, n, h=30, caption='Cell %d' % i) for i in range(1, 7)]
    elif kind == 'Collapse':
        main = item(kind, n, w=260, h=120, caption='More options')
        extra = [item('CheckBox', 'CheckBox1', n, 12, 48, w=200, caption='Show hidden files'), item('CheckBox', 'CheckBox2', n, 12, 78, w=200, caption='Sort by date', checked=True)]
    elif kind == 'Indicator':
        main = item(kind, n, left=12, top=20, text='3')
        extra = [item('Button', 'Inbox', n, caption='Inbox')]
        size = (140, 70)
    elif kind == 'Card':
        main = item(kind, n, w=280, h=170, caption='Ada Lovelace', subtitle='Mathematician', avatar='AL')
        extra = [item('Label', 'Label1', n, 14, 64, w=250, caption='Wrote the first program, in 1843.'),
                 item('Button', 'ButtonMore', n, 14, 120, w=90, h=30, caption='Read more'),
                 item('Button', 'ButtonFollow', n, 112, 120, w=80, h=30, caption='Follow')]
    elif kind == 'Accordion':
        main = item(kind, n, w=300, h='auto')
        extra = [item('Collapse', 'Q1', n, w='100%', h=86, caption='What is cgr?', open=True),
                 item('Label', 'A1', 'Q1', 14, 46, w=270, caption='A language that compiles to C.'),
                 item('Collapse', 'Q2', n, w='100%', h=86, caption='Is it fast?', open=False),
                 item('Collapse', 'Q3', n, w='100%', h=86, caption='Does it run on Windows?', open=False)]
        size = (324, 200)
    elif kind == 'Toolbar':
        main = item(kind, n, w=360, h=42)
        extra = [item('IconButton', 'B' + ic, n, icon=ic) for ic in ['new', 'open', 'save']] + \
                [item('Divider', 'Sep1', n, w=1, h=24, orientation='vertical')] + \
                [item('IconButton', 'Bbold', n, icon='bold', toggle=True, checked=True), item('IconButton', 'Bitalic', n, icon='italic', toggle=True),
                 item('IconButton', 'Bunderline', n, icon='underline', toggle=True)] + \
                [item('Divider', 'Sep2', n, w=1, h=24, orientation='vertical'), item('IconButton', 'Bprint', n, w=80, icon='print', caption='Print')]
        size = (384, 66)
    elif kind == 'Drawer':
        main = item(kind, n, caption='Menu', w=220, h=200)
        extra = [item('IconButton', 'Bhome', n, 10, 10, w=190, h=34, icon='home', caption='Home'),
                 item('IconButton', 'Bset', n, 10, 48, w=190, h=34, icon='settings', caption='Settings'),
                 item('IconButton', 'Bhelp', n, 10, 86, w=190, h=34, icon='help', caption='Help')]
        size = (520, 280)
    elif kind == 'IconButton':
        main = item(kind, n, icon='save')
        extra = [item(kind, 'IconButton2', left=52, icon='bold', toggle=True, checked=True),
                 item(kind, 'IconButton3', left=92, w=96, icon='print', caption='Print', look='outline'),
                 item(kind, 'IconButton4', left=196, w=96, icon='add', caption='Add', look='solid')]
        size = (310, 56)
    elif kind == 'Autocomplete':
        main = item(kind, n, w=220, h=32)
        size = (260, 340)
    elif kind == 'ChipSet':
        main = item(kind, n, w=300, h=36)
    elif kind == 'Dialog':
        main = item(kind, n, caption='Delete the file?', w=300, h=96)
        extra = [item('Label', 'Label1', n, 14, 14, w=270, caption='This cannot be undone.'),
                 item('Button', 'ButtonYes', n, 108, 52, w=84, h=30, caption='Delete', closes='yes'),
                 item('Button', 'ButtonNo', n, 202, 52, w=84, h=30, caption='Cancel', closes='cancel')]
        size = (420, 220)
    elif kind == 'Splitter':
        box = item('FlexBox', 'FlexBox1', w=320, h=100, direction='row', align='stretch', gap=0, padding=0, framed=True)
        extra = [item('Panel', 'Left', 'FlexBox1', w=110, h=100, framed=False, background='surface.default'),
                 item(kind, n, 'FlexBox1'),
                 item('Panel', 'Right', 'FlexBox1', w=120, h=100, framed=False, grow=1),
                 item('Label', 'LabelLeft', 'Left', 10, 10, w=90, caption='Folders'),
                 item('Label', 'LabelRight', 'Right', 10, 10, w=150, caption='Files')]
        out[kind] = design([box] + extra, 344, 124)
        continue
    elif kind in ('Pages', 'Page'):
        main = item('Pages', 'Pages1', w=340, h=150)
        extra = [item('Page', 'PageGeneral', 'Pages1', caption='General'), item('Page', 'PageAdvanced', 'Pages1', caption='Advanced'),
                 item('CheckBox', 'CheckBox1', 'PageGeneral', 14, 14, w=220, caption='Start with the system', checked=True),
                 item('CheckBox', 'CheckBox2', 'PageGeneral', 14, 44, w=220, caption='Check for updates'),
                 item('CheckBox', 'CheckBox3', 'PageAdvanced', 14, 14, w=220, caption='Write a log file')]
    elif kind == 'Image':
        main = item(kind, n, w=72, h=72, src=logo, alt='The cgr logo')
    elif kind == 'Avatar':
        main = item(kind, n)
        extra = [item(kind, 'Avatar2', left=60, src=logo, shape='rounded')]
        size = (120, 64)
    elif kind == 'Badge':
        main = item(kind, n, caption='New')
        extra = [item(kind, 'Badge2', left=92, caption='Beta', variant='warning', look='soft'),
                 item(kind, 'Badge3', left=172, w=80, caption='Done', variant='success', look='outline')]
        size = (270, 48)
    elif kind == 'TreeView':
        main = item(kind, n, w=220, h=230)
        extra = [item(kind, 'TreeView2', left=248, w=220, h=230, checkboxes=True, icons=False, ticked='Documents/Reports\nMusic', itemIndex=4)]
        size = (480, 254)
    elif kind == 'Chart':
        # several kinds side by side
        L = 'Jan\nFeb\nMar\nApr\nMay\nJun'
        main = item(kind, n, 12, 12, w=330, h=200, smooth=True)
        extra = [item(kind, 'Chart2', left=354, top=12, w=330, h=200, **{'kind': 'bar'}),
                 item(kind, 'Chart3', left=12, top=224, w=330, h=200, **{'kind': 'donut'}, series='Share | 40, 25, 15, 10, 6, 4', labels=L),
                 item(kind, 'Chart4', left=354, top=224, w=330, h=200, **{'kind': 'heatMap'}, labels='Mon\nTue\nWed\nThu\nFri',
                      series='Morning | 3, 7, 2, 9, 4\nAfternoon | 8, 5, 6, 3, 10\nEvening | 1, 2, 9, 7, 5')]
        extra += [item(kind, 'Chart5', left=12, top=436, w=330, h=220, **{'kind': 'radar'}, labels='Speed\nPower\nRange\nComfort\nPrice\nSafety',
                       series='Model A | 8, 6, 7, 5, 4, 9\nModel B | 5, 9, 4, 7, 8, 6'),
                  item(kind, 'Chart6', left=354, top=436, w=330, h=220, legend=False, **{'kind': 'sankey'},
                       series='Salary -> Budget | 3000\nSide jobs -> Budget | 800\nBudget -> Rent | 1200\nBudget -> Food | 600\nBudget -> Savings | 900\nBudget -> Other | 1100')]
        size = (700, 670)
    elif kind == 'DateRange':
        # the calendar open (shots.js clicks it), with room for it
        main = item(kind, n, w=250, **{'from': '2026-12-21', 'to': '2026-12-27'})
        size = (560, 340)
    else:
        main = item(kind, n)
    w = size[0] if size else int(main['width'] if isinstance(main['width'], (int, float)) else 200) + 24
    h = size[1] if size else int(main['height'] if isinstance(main['height'], (int, float)) else 60) + 24
    out[kind] = design([main] + extra, w, h)
json.dump(out, open('/tmp/ref/designs.json', 'w'))
# every type, for gui/gui.cgr
allw = []
for kind in types:
    if kind == 'Splitter':
        allw.append(item('FlexBox', 'SplitBox'))
        allw.append(item(kind, kind + '1', 'SplitBox'))
    elif kind == 'Page':
        allw.append(item(kind, kind + '1', 'Pages1'))
    else:
        allw.append(item(kind, kind + '1'))
json.dump(design(allw, 400, 300), open('/tmp/ref/all.json', 'w'))
print(len(out))
